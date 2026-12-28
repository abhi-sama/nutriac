package compiler

import (
	"fmt"
	"regexp"
	"regexp/syntax"
	"strings"
	"unicode/utf8"

	"github.com/nutria-lang/nutriac/ast"

	"github.com/nutria-lang/nutriac/token"
)

const (
	regexPatternLimit = 4 << 10
	regexTextLimit    = 1 << 20
	regexProgramLimit = 4096
	regexGroupLimit   = 64
)

type regexPattern struct {
	compiled          *regexp.Regexp
	sourceBytes, work int
}

func regexModule() *module {
	return &module{name: "regex", native: map[string]builtin{
		"Compile":    regexCompile("regex.Compile", false),
		"TryCompile": regexCompile("regex.TryCompile", true),
		"Match":      regexSearch("regex.Match", false),
		"FindFirst":  regexSearch("regex.FindFirst", true),
	}}
}

func regexCompile(op string, recoverable bool) builtin {
	return func(m *machine, at token.Pos, args []any) any {
		if len(args) != 1 {
			failRegex(at, "%s expects one String pattern", op)
		}
		pattern, ok := args[0].(string)
		if !ok {
			failRegex(at, "%s expects a String pattern, got %s", op, typeName(args[0]))
		}
		if len(pattern) <= regexPatternLimit {
			m.charge(at, 1+len(pattern)/16)
		}
		work, reason, limit := inspectRegex(pattern)
		if reason != "" {
			if recoverable && !limit {
				return inputResult{failure: &inputFailure{code: "invalid_pattern", message: op + ": " + reason}}
			}
			failRegex(at, "%s: %s", op, reason)
		}
		m.charge(at, work)
		compiled, err := regexp.Compile(pattern)
		if err != nil {
			// Keep the same policy if Go's compiler rejects a pattern after parsing.
			if recoverable {
				return inputResult{failure: &inputFailure{code: "invalid_pattern", message: op + ": " + err.Error()}}
			}
			failRegex(at, "%s: %s", op, err.Error())
		}
		out := &regexPattern{compiled: compiled, sourceBytes: len(pattern), work: work}
		if recoverable {
			return inputResult{value: out}
		}
		return out
	}
}

// Validate with the same dialect that regexp.Compile uses. Estimate expansion
// before invoking the engine, so nested counted repeats cannot turn a short
// source pattern into a disproportionately large compiled program.
func inspectRegex(pattern string) (work int, reason string, limit bool) {
	if len(pattern) > regexPatternLimit {
		return 0, "pattern exceeds the 4096-byte limit", true
	}
	tree, err := syntax.Parse(pattern, syntax.Perl)
	if err != nil {
		if e, ok := err.(*syntax.Error); ok {
			if e.Code == syntax.ErrLarge || e.Code == syntax.ErrNestingDepth {
				return 0, "pattern exceeds the regex complexity limit", true
			}
			return 0, regexSyntaxMessage(e), false
		}
		return 0, err.Error(), false
	}
	if tree.MaxCap() > regexGroupLimit {
		return 0, "pattern exceeds the 64-capture limit", true
	}
	work = regexWork(tree)
	if work > regexProgramLimit {
		return 0, "pattern exceeds the regex complexity limit", true
	}
	return work, "", false
}

func regexSyntaxMessage(e *syntax.Error) string {
	// Include the offending fragment without echoing a long input in an
	// editor diagnostic or a recoverable Result.
	fragment := e.Expr
	if fragment == "" {
		return string(e.Code)
	}
	if len(fragment) > 48 {
		end := 48
		for end > 0 && !utf8.RuneStart(fragment[end]) {
			end--
		}
		return fmt.Sprintf("%s: %q…", e.Code, fragment[:end])
	}
	return fmt.Sprintf("%s: %q", e.Code, fragment)
}

func regexWork(tree *syntax.Regexp) int {
	work := 1
	switch tree.Op {
	case syntax.OpLiteral:
		work += len(tree.Rune)
	case syntax.OpCharClass:
		work += len(tree.Rune) / 8
	}
	for _, sub := range tree.Sub {
		cost := regexWork(sub)
		if cost > regexProgramLimit {
			return cost
		}
		if tree.Op == syntax.OpRepeat {
			count := tree.Max
			if count < 0 {
				count = tree.Min + 1
			}
			cost = (cost + 1) * count
		}
		work += cost
		if work > regexProgramLimit {
			return work
		}
	}
	return work
}

func regexSearch(op string, find bool) builtin {
	return func(m *machine, at token.Pos, args []any) any {
		if len(args) != 2 {
			failRegex(at, "%s expects a compiled pattern and a String", op)
		}
		pattern, ok := args[0].(*regexPattern)
		if !ok {
			failRegex(at, "%s expects a compiled pattern, got %s", op, typeName(args[0]))
		}
		text, ok := args[1].(string)
		if !ok {
			failRegex(at, "%s expects a String, got %s", op, typeName(args[1]))
		}
		if len(text) > regexTextLimit {
			failRegex(at, "%s: text exceeds the 1 MiB limit", op)
		}
		m.charge(at, pattern.work*(1+len(text)/64))
		if !find {
			return pattern.compiled.MatchString(text)
		}
		return regexFirst(m, at, pattern.compiled, text)
	}
}

func regexFirst(m *machine, at token.Pos, pattern *regexp.Regexp, text string) *ordered {
	indices := pattern.FindStringSubmatchIndex(text)
	if indices == nil {
		return regexMatchResult(false, "", &list{})
	}
	totalBytes := 0
	for i := 0; i < len(indices); i += 2 {
		if indices[i] >= 0 {
			totalBytes += indices[i+1] - indices[i]
			if totalBytes > regexTextLimit {
				failRegex(at, "regex.FindFirst: captured text exceeds the 1 MiB limit")
			}
		}
	}
	m.charge(at, len(indices)+totalBytes/32)
	// Copy slices so a small retained match does not retain all its input.
	whole := strings.Clone(text[indices[0]:indices[1]])
	names := pattern.SubexpNames()
	groups := &list{boxed: make([]any, 0, len(names)-1)}
	for i, name := range names[1:] {
		start, end := indices[2*i+2], indices[2*i+3]
		value := ""
		if start >= 0 {
			value = strings.Clone(text[start:end])
		}
		groups.boxed = append(groups.boxed, &ordered{
			keys:  []any{"name", "matched", "text"},
			items: map[any]any{"name": name, "matched": start >= 0, "text": value},
		})
	}
	return regexMatchResult(true, whole, groups)
}

func regexMatchResult(found bool, text string, groups *list) *ordered {
	return &ordered{
		keys:  []any{"found", "text", "groups"},
		items: map[any]any{"found": found, "text": text, "groups": groups},
	}
}

// Keep cold diagnostic construction out of callers.
//
//go:noinline
func failRegex(at token.Pos, format string, args ...any) {
	panic(&token.Diagnostic{At: at, Code: token.InvalidRegex, Message: fmt.Sprintf(format, args...)})
}

// Diagnose only statically resolved calls to Compile on the standard module.
// TryCompile deliberately handles bad patterns as values, even for literals.
func (m *machine) checkPatternLiteral(e *ast.Expr, fn *function, visible map[string]token.Pos) {
	if e.Kind != "call" || len(e.Args) != 2 || e.Args[1].Kind != "string" {
		return
	}
	callee, arg := e.Args[0], e.Args[1]
	if callee.Kind != "member" || callee.Text != "Compile" || len(callee.Args) != 1 || callee.Args[0].Kind != "identifier" {
		return
	}
	alias := callee.Args[0].Text
	if _, shadowed := visible[alias]; shadowed || fn.ambiguousImports[alias] {
		return
	}
	mod := fn.imports[alias]
	if mod == nil || mod.native == nil {
		return
	}
	var reason, code string
	switch mod.name {
	case "regex":
		_, reason, _ = inspectRegex(arg.Text)
		code = token.InvalidRegex
	case "glob":
		_, _, reason, _ = inspectGlob(arg.Text)
		code = token.InvalidGlob
	}
	if reason != "" {
		m.report(&token.Diagnostic{At: arg.At, Range: arg.Range, Code: code, Message: mod.name + ".Compile: " + reason})
	}
}
