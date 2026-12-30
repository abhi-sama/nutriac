package compiler

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/nutria-lang/nutriac/token"
)

func textModule() *module {
	return &module{name: "text", callModes: map[string]nativeCallMode{"HasPrefix": nativeLine, "HasSuffix": nativeLine, "Contains": nativeLine, "HasAnySuffix": nativeLine, "IsBlank": nativeLine, "CodePoint": nativeSpan, "FromCodePoint": nativeSpan, "TryCodePoint": nativeSpan, "TryFromCodePoint": nativeSpan}, native: map[string]builtin{
		"ByteLen":          textByteLen,
		"CodePoint":        textScalarConversion("text.CodePoint", false, false),
		"FromCodePoint":    textScalarConversion("text.FromCodePoint", true, false),
		"TryCodePoint":     textScalarConversion("text.TryCodePoint", false, true),
		"TryFromCodePoint": textScalarConversion("text.TryFromCodePoint", true, true),
		"Lines": func(m *machine, at token.Pos, args []any) any {
			if len(args) != 1 {
				m.fail(at, "text.Lines expects one relative path")
			}
			path, ok := args[0].(string)
			if !ok {
				m.fail(at, "text.Lines expects a string path")
			}
			m.relativeParts(path, at)
			m.requireReadGrant(at, path)
			return textLines{path: path, at: at}
		},
		"ReadLine": (*machine).readStdinLine,
		"StdinLines": func(m *machine, at token.Pos, args []any) any {
			if len(args) != 0 {
				stdinError(at, "StdinLines", "expected no arguments")
			}
			m.requireStdin(at, "StdinLines")
			return textLines{stdin: true}
		},
		"Load": func(m *machine, at token.Pos, args []any) any {
			return m.loadTextResult(at, args, "text.Load").requireValue(m, at)
		},
		"TryCreate": (*machine).tryCreateText,
		"TryLoad": func(m *machine, at token.Pos, args []any) any {
			return m.loadTextResult(at, args, "text.TryLoad")
		},
		"TryLines": func(m *machine, at token.Pos, args []any) any {
			path := m.textPathArgument(at, args, "text.TryLines")
			m.relativeParts(path, at)
			m.requireReadGrant(at, path)
			return textTryLines{path: path, at: at}
		},
		"WordCounts":     (*machine).textWordCounts,
		"Repeat":         (*machine).repeatText,
		"Split":          (*machine).splitText,
		"TrimSpace":      (*machine).trimTextSpace,
		"Join":           (*machine).joinText,
		"Format":         (*machine).formatText,
		"HasPrefix":      matchText("HasPrefix", strings.HasPrefix, false),
		"HasAnySuffix":   (*machine).hasAnySuffix,
		"IsBlank":        (*machine).isBlankText,
		"HasSuffix":      matchText("HasSuffix", strings.HasSuffix, false),
		"Contains":       matchText("Contains", strings.Contains, true),
		"NewReplacer":    newTextReplacer("text.NewReplacer", false),
		"TryNewReplacer": newTextReplacer("text.TryNewReplacer", true),
		"Replace":        (*machine).replaceText,
		"Words": func(m *machine, at token.Pos, args []any) any {
			s := m.textArgument(at, "text.Words", args)
			out := &list{}
			m.scanWordRuns(at, s, true, func(word string) {
				out.boxed = append(out.boxed, word)
			})
			return out
		},
		"Lower": func(m *machine, at token.Pos, args []any) any {
			s := m.textArgument(at, "text.Lower", args)
			m.charge(at, utf8.RuneCountInString(s))
			out := strings.ToLower(s)
			if len(out) > sourceLimit {
				m.fail(at, "text.Lower output exceeds size limit")
			}
			return out
		},
	}}
}

// ByteLen reads the stored UTF-8 byte length, without decoding or copying.
func textByteLen(m *machine, at token.Pos, args []any) any {
	return int64(len(m.textArgument(at, "text.ByteLen", args)))
}

func (m *machine) textPathArgument(at token.Pos, args []any, name string) string {
	if len(args) != 1 {
		m.fail(at, "%s expects one relative path", name)
	}
	path, ok := args[0].(string)
	if !ok {
		m.fail(at, "%s expects a string path", name)
	}
	return path
}

func (m *machine) loadTextResult(at token.Pos, args []any, name string) inputResult {
	path := m.textPathArgument(at, args, name)
	return captureInput(func() any {
		data := m.readInputFile(at, path)
		if !utf8.Valid(data) {
			failInput("invalid_utf8", "text input must be valid UTF-8")
		}
		return string(data)
	})
}

const (
	codePointCountMessage = "expected exactly one Unicode scalar"
	codePointValueMessage = "expected a Unicode scalar value"
)

func singleTextScalar(s string) (int64, bool) {
	r, width := utf8.DecodeRuneInString(s)
	// A valid U+FFFD takes three bytes; RuneError with width 1 is invalid UTF-8.
	return int64(r), width != 0 && width == len(s) &&
		!(r == utf8.RuneError && width == 1)
}

func validTextScalar(n int64) bool {
	return n >= 0 && n <= utf8.MaxRune && (n < 0xD800 || n > 0xDFFF)
}

func textScalarDiagnostic(at token.Pos, span token.Span, name, message string) *token.Diagnostic {
	return &token.Diagnostic{
		At: at, Range: span, Code: token.InvalidCodePoint,
		Message: name + ": " + message,
	}
}

// Native calls receive the call position; the evaluator supplies the actual
// source argument on this diagnostic path, including calls through aliases.
//
//go:noinline
func (m *machine) failTextScalar(at token.Pos, name, message string) {
	var span token.Span
	if e := m.nativeCall; e != nil && e.At == at && len(e.Args) == 2 {
		arg := e.Args[1]
		at, span = arg.At, arg.Range
	}
	panic(textScalarDiagnostic(at, span, name, message))
}

// Keep one conversion body instead of inlining four captured wrappers.
//
//go:noinline
func textScalarConversion(name string, fromCodePoint, recoverData bool) builtin {
	return func(m *machine, at token.Pos, args []any) any {
		if len(args) != 1 {
			panic(wrongArgumentCount(at, name, 1, len(args)))
		}
		var value any
		var ok bool
		code, message := "invalid_code_point_count", codePointCountMessage
		if fromCodePoint {
			n, isInt := args[0].(int64)
			if !isInt {
				m.failTextScalar(at, name, "expected an Int")
			}
			m.step(at)
			ok = validTextScalar(n)
			if ok {
				value = string(rune(n))
			}
			code, message = "invalid_code_point", codePointValueMessage
		} else {
			s, isString := args[0].(string)
			if !isString {
				m.failTextScalar(at, name, "expected a String")
			}
			m.step(at)
			n, valid := singleTextScalar(s)
			ok = valid
			if ok {
				value = n
			}
		}
		if !ok {
			if recoverData {
				return inputResult{failure: &inputFailure{code: code, message: message}}
			}
			m.failTextScalar(at, name, message)
		}
		if recoverData {
			return inputResult{value: value}
		}
		return value
	}
}

// matchText implements literal predicates without allocating or normalizing strings.
func matchText(name string, match func(string, string) bool, searches bool) builtin {
	return func(m *machine, at token.Pos, args []any) any {
		fail := func(message string) {
			panic(&token.Diagnostic{At: at, Code: token.InvalidTextMatch, Message: "text." + name + ": " + message})
		}
		if len(args) != 2 {
			fail("expected two Strings: input and pattern")
		}
		s, sok := lineArgument(args[0])
		pattern, pok := lineArgument(args[1])
		if !sok || !pok {
			fail(fmt.Sprintf("expected two Strings: input and pattern, got %s and %s", typeName(args[0]), typeName(args[1])))
		}
		if len(s) > sourceLimit || len(pattern) > sourceLimit {
			fail("input and pattern must each be at most 1 MiB")
		}
		if len(pattern) == 0 {
			return true
		}
		if len(pattern) > len(s) {
			return false
		}
		size := len(pattern)
		if searches {
			size = len(s)
		}
		m.charge(at, (size+15)/16)
		return match(s, pattern)
	}
}

// hasAnySuffix meters each candidate and validates the entire list.
func (m *machine) hasAnySuffix(at token.Pos, args []any) any {
	fail := func(msg string) {
		panic(&token.Diagnostic{At: at, Code: token.InvalidTextMatch, Message: "text.HasAnySuffix: " + msg})
	}
	if len(args) != 2 {
		fail("expected a String and a List of Strings")
	}
	in, sok := lineArgument(args[0])
	suffixes, lok := args[1].(*list)
	if !sok || !lok {
		fail("expected a String and a List of Strings")
	}
	if len(in) > sourceLimit || suffixes.length() > 64 {
		fail("input must be at most 1 MiB and the list at most 64 suffixes")
	}
	matched := false
	for i := 0; i < suffixes.length(); i++ {
		item := suffixes.item(i)
		suffix, ok := item.(string)
		if !ok || len(suffix) > sourceLimit {
			fail("each suffix must be a String of at most 1 MiB")
		}
		if matched || len(suffix) == 0 || len(suffix) > len(in) {
			m.step(at)
		} else {
			m.charge(at, (len(suffix)+15)/16)
		}
		matched = matched || strings.HasSuffix(in, suffix)
	}
	return matched
}

// isBlankText uses the same Unicode whitespace rule as TrimSpace, but
// charges for the bytes examined and stops at the first non-space rune.
func (m *machine) isBlankText(at token.Pos, args []any) any {
	fail := func(msg string) {
		panic(&token.Diagnostic{At: at, Code: token.InvalidTextMatch, Message: "text.IsBlank: " + msg})
	}
	if len(args) != 1 {
		fail("expected one String")
	}
	in, ok := lineArgument(args[0])
	if !ok {
		fail("expected one String")
	}
	if len(in) > sourceLimit {
		fail("input must be at most 1 MiB")
	}
	for i := 0; i < len(in); {
		r, width := utf8.DecodeRuneInString(in[i:])
		i += width
		if !unicode.IsSpace(r) {
			m.charge(at, (i+15)/16)
			return false
		}
	}
	m.charge(at, (len(in)+15)/16)
	return true
}

func (m *machine) textArgument(at token.Pos, name string, args []any) string {
	if len(args) != 1 {
		m.fail(at, "%s expects one string", name)
	}
	s, ok := args[0].(string)
	if !ok {
		m.fail(at, "%s expects a string", name)
	}
	if len(s) > sourceLimit {
		m.fail(at, "%s input exceeds size limit", name)
	}
	return s
}

// scanWordRuns emits slices of s without materializing an intermediate list.
// text.Words preserves its original per-rune charge; WordCounts meters separately.
func (m *machine) scanWordRuns(at token.Pos, s string, meterRunes bool, emit func(string)) {
	start := -1
	for i, r := range s {
		if meterRunes {
			m.step(at)
		}
		if unicode.IsLetter(r) || (start >= 0 && unicode.IsMark(r)) {
			if start < 0 {
				start = i
			}
		} else if start >= 0 {
			emit(s[start:i])
			start = -1
		}
	}
	if start >= 0 {
		emit(s[start:])
	}
}

func (m *machine) repeatText(at token.Pos, args []any) any {
	fail := func(format string, args ...any) {
		panic(&token.Diagnostic{At: at, Code: token.InvalidRepeat, Message: "text.Repeat: " + fmt.Sprintf(format, args...)})
	}
	if len(args) != 2 {
		fail("expected a String and an Int count")
	}
	s, ok := args[0].(string)
	count, countOK := args[1].(int64)
	if !ok || !countOK {
		fail("expected a String and an Int count, got %s and %s", typeName(args[0]), typeName(args[1]))
	}
	if count < 0 {
		fail("count must be non-negative; got %d", count)
	}
	if count == 0 || len(s) == 0 {
		return ""
	}
	// Divide first; count can be MaxInt and the interpreter may be Wasm32.
	if count > int64(sourceLimit/len(s)) {
		fail("output exceeds 1 MiB")
	}
	size := len(s) * int(count)
	// Meter produced bytes while leaving a single 1 MiB result usable.
	m.charge(at, (size+15)/16)
	return strings.Repeat(s, int(count))
}

// splitFieldLimit bounds the list allocation even for delimiter-heavy input.
const splitFieldLimit = 16 * 1024

func (m *machine) splitText(at token.Pos, args []any) any {
	fail := func(message string) {
		panic(&token.Diagnostic{At: at, Code: token.InvalidSplit, Message: "text.Split: " + message})
	}
	if len(args) != 2 {
		fail("expected two Strings: input and separator")
	}
	s, inputOK := args[0].(string)
	sep, sepOK := args[1].(string)
	if !inputOK || !sepOK {
		fail("expected two Strings: input and separator")
	}
	if sep == "" {
		fail("separator must not be empty")
	}
	if len(s) > sourceLimit || len(sep) > sourceLimit {
		fail("input and separator must each be at most 1 MiB")
	}
	// Bound and charge scanning before counting, then charge the result
	// before allocating it. In particular, never allocate a partial list.
	m.charge(at, (len(s)+15)/16+(len(sep)+15)/16)
	fields := strings.Count(s, sep) + 1
	if fields > splitFieldLimit {
		fail("result exceeds 16,384 fields")
	}
	m.charge(at, fields)
	items := make([]any, fields)
	for i := 0; i+1 < fields; i++ {
		offset := strings.Index(s, sep)
		items[i] = s[:offset]
		s = s[offset+len(sep):]
	}
	items[fields-1] = s
	return &list{boxed: items}
}

func (m *machine) trimTextSpace(at token.Pos, args []any) any {
	fail := func(message string) {
		panic(&token.Diagnostic{At: at, Code: token.InvalidTrimSpace, Message: "text.TrimSpace: " + message})
	}
	if len(args) != 1 {
		fail("expected one String")
	}
	s, ok := args[0].(string)
	if !ok {
		fail("expected a String, got " + typeName(args[0]))
	}
	if len(s) > sourceLimit {
		fail("input exceeds 1 MiB")
	}
	m.charge(at, (len(s)+15)/16)
	return strings.TrimSpace(s)
}

func (m *machine) joinText(at token.Pos, args []any) any {
	fail := func(message string) {
		panic(&token.Diagnostic{At: at, Code: token.InvalidJoin, Message: "text.Join: " + message})
	}
	if len(args) != 2 {
		fail("expected a List and a String separator")
	}
	parts, partsOK := args[0].(*list)
	sep, sepOK := args[1].(string)
	if !partsOK || !sepOK {
		fail(fmt.Sprintf("expected a List and a String separator, got %s and %s", typeName(args[0]), typeName(args[1])))
	}
	count := parts.length()
	if count == 0 {
		return ""
	}
	m.charge(at, count)
	// Check before multiplication; on Wasm32 int has only 32 bits.
	if len(sep) != 0 && count-1 > sourceLimit/len(sep) {
		fail("output exceeds 1 MiB")
	}
	size := (count - 1) * len(sep)
	for i := 0; i < parts.length(); i++ {
		item := parts.item(i)
		part, ok := item.(string)
		if !ok {
			fail(fmt.Sprintf("item at index %d must be a String, got %s", i, typeName(item)))
		}
		if len(part) > sourceLimit-size {
			fail("output exceeds 1 MiB")
		}
		size += len(part)
	}
	m.charge(at, (size+15)/16)
	if count == 1 {
		return parts.item(int(0)).(string)
	}
	var builder strings.Builder
	builder.Grow(size)
	for i := 0; i < parts.length(); i++ {
		item := parts.item(i)
		if i != 0 {
			builder.WriteString(sep)
		}
		builder.WriteString(item.(string))
	}
	return builder.String()
}
