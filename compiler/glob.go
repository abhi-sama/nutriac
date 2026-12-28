package compiler

import (
	"fmt"
	"regexp"
	"regexp/syntax"
	"strings"
	"unicode/utf8"

	"github.com/nutria-lang/nutriac/token"
)

const (
	globPatternLimit = 4 << 10
	globPathLimit    = 64 << 10
	globProgramLimit = 2048
)

type globPattern struct {
	compiled          *regexp.Regexp
	sourceBytes, work int
}

func globModule() *module {
	return &module{name: "glob", callModes: map[string]nativeCallMode{"Match": nativeLine}, native: map[string]builtin{
		"Compile":    globCompile("glob.Compile", false),
		"TryCompile": globCompile("glob.TryCompile", true),
		"Match":      (*machine).matchGlob,
	}}
}

// Keep cold diagnostic construction out of callers.
//
//go:noinline
func failGlob(at token.Pos, message string) {
	panic(&token.Diagnostic{At: at, Code: token.InvalidGlob, Message: message})
}

func globCompile(op string, recoverable bool) builtin {
	return func(m *machine, at token.Pos, args []any) any {
		if len(args) != 1 {
			failGlob(at, op+": expected one String pattern")
		}
		pattern, ok := args[0].(string)
		if !ok {
			failGlob(at, op+": expected one String pattern")
		}
		if len(pattern) <= globPatternLimit {
			m.charge(at, 1+(len(pattern)+15)/16)
		}
		expr, work, reason, limit := inspectGlob(pattern)
		if reason != "" {
			if recoverable && !limit {
				return inputResult{failure: &inputFailure{code: "invalid_pattern", message: op + ": " + reason}}
			}
			failGlob(at, op+": "+reason)
		}
		m.charge(at, work)
		re, err := regexp.Compile(expr)
		if err != nil {
			failGlob(at, op+": could not compile the bounded glob")
		}
		out := &globPattern{compiled: re, sourceBytes: len(pattern), work: work}
		if recoverable {
			return inputResult{value: out}
		}
		return out
	}
}

func (m *machine) matchGlob(at token.Pos, args []any) any {
	if len(args) != 2 {
		failGlob(at, "glob.Match: expected a compiled glob and a String path")
	}
	pattern, pok := args[0].(*globPattern)
	path, sok := lineArgument(args[1])
	if !pok || !sok {
		failGlob(at, "glob.Match: expected a compiled glob and a String path")
	}
	if len(path) > globPathLimit {
		failGlob(at, "glob.Match: path exceeds the 64 KiB limit")
	}
	// The translated RE2 program does not backtrack exponentially. Charge
	// for program size times input bytes, including the work of short paths.
	m.charge(at, 1+(pattern.work*(len(path)+1)+127)/128)
	return pattern.compiled.MatchString(path)
}

func inspectGlob(pattern string) (expr string, work int, reason string, limit bool) {
	if len(pattern) > globPatternLimit {
		return "", 0, "pattern exceeds the 4096-byte limit", true
	}
	if pattern == "" || !utf8.ValidString(pattern) {
		return "", 0, "expected a nonempty UTF-8 pattern", false
	}
	parts := strings.Split(pattern, "/")
	// Adjacent recursive segments are equivalent to a single recursive segment.
	segments := parts[:0]
	for _, part := range parts {
		if part == "**" && len(segments) > 0 && segments[len(segments)-1] == "**" {
			continue
		}
		segments = append(segments, part)
	}
	var b strings.Builder
	b.WriteString("\\A")
	for i, segment := range segments {
		if i > 0 && segments[i-1] != "**" {
			b.WriteByte('/')
		}
		switch {
		case segment == "**" && len(segments) == 1:
			b.WriteString("(?s:.*)")
		case segment == "**" && i == len(segments)-1:
			b.WriteString("(?:[^/]+/)*[^/]+")
		case segment == "**":
			b.WriteString("(?:[^/]+/)*")
		default:
			if why := writeGlobSegment(&b, segment); why != "" {
				return "", 0, why, false
			}
		}
	}
	b.WriteString("\\z")
	expr = b.String()
	tree, err := syntax.Parse(expr, syntax.Perl)
	if err != nil {
		return "", 0, "invalid glob pattern", false
	}
	work = regexWork(tree)
	if work > globProgramLimit {
		return "", 0, "pattern exceeds the glob complexity limit", true
	}
	return expr, work, "", false
}

func writeGlobSegment(b *strings.Builder, segment string) string {
	for len(segment) != 0 {
		r, n := utf8.DecodeRuneInString(segment)
		segment = segment[n:]
		switch r {
		case '*':
			if strings.HasPrefix(segment, "*") {
				return "** must occupy an entire path segment"
			}
			b.WriteString("[^/]*")
		case '?':
			b.WriteString("[^/]")
		case '[':
			remaining, why := writeGlobClass(b, segment)
			if why != "" {
				return why
			}
			segment = remaining
		case '\\':
			if len(segment) == 0 {
				return "dangling escape; write a slash literally"
			}
			r, n = utf8.DecodeRuneInString(segment)
			b.WriteString(regexp.QuoteMeta(segment[:n]))
			segment = segment[n:]
		default:
			b.WriteString(regexp.QuoteMeta(string(r)))
		}
	}
	return ""
}

func writeGlobClass(out *strings.Builder, segment string) (rest, reason string) {
	var body strings.Builder
	body.WriteByte('[')
	if strings.HasPrefix(segment, "!") || strings.HasPrefix(segment, "^") {
		body.WriteByte('^')
		segment = segment[1:]
	}
	items := 0
	for len(segment) != 0 {
		r, n := utf8.DecodeRuneInString(segment)
		segment = segment[n:]
		if r == ']' && items != 0 {
			body.WriteByte(']')
			parsed, err := syntax.Parse(body.String(), syntax.Perl)
			if err != nil {
				return "", "invalid character class or range"
			}
			var ranges []rune
			switch parsed.Op {
			case syntax.OpLiteral:
				ranges = []rune{parsed.Rune[0], parsed.Rune[0]}
			case syntax.OpCharClass:
				ranges = parsed.Rune
			case syntax.OpAnyChar:
				ranges = []rune{0, utf8.MaxRune}
			case syntax.OpAnyCharNotNL:
				ranges = []rune{0, '\n' - 1, '\n' + 1, utf8.MaxRune}
			}
			// Strip '/' even from negated classes and from ranges covering it.
			out.WriteByte('[')
			wrote := false
			for i := 0; i+1 < len(ranges); i += 2 {
				lo, hi := ranges[i], ranges[i+1]
				if lo <= '/' && hi >= '/' {
					if lo < '/' {
						writeGlobRuneRange(out, lo, '/'-1)
						wrote = true
					}
					if hi > '/' {
						writeGlobRuneRange(out, '/'+1, hi)
						wrote = true
					}
				} else {
					writeGlobRuneRange(out, lo, hi)
					wrote = true
				}
			}
			if !wrote {
				return "", "character class cannot match any character within a path segment"
			}
			out.WriteByte(']')
			return segment, ""
		}
		escaped := r == '\\'
		if escaped {
			if len(segment) == 0 {
				return "", "dangling escape in character class"
			}
			r, n = utf8.DecodeRuneInString(segment)
			segment = segment[n:]
		}
		if r == '-' && !escaped && items > 0 && !strings.HasPrefix(segment, "]") {
			body.WriteByte('-')
		} else {
			writeGlobRuneRange(&body, r, r)
		}
		items++
	}
	return "", "unterminated character class"
}

func writeGlobRuneRange(b *strings.Builder, lo, hi rune) {
	fmt.Fprintf(b, "\\x{%x}", lo)
	if lo != hi {
		fmt.Fprintf(b, "-\\x{%x}", hi)
	}
}
