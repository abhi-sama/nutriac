//go:build nutria_experimental_typed_json

package compiler

import (
	"fmt"
	"math"
	"strconv"
	"unicode/utf8"

	"github.com/nutria-lang/nutriac/token"
)

// The same immutable linked shape drives encoding, decoding and schema export.
// A successful result is a detached String that the strict Document parser
// accepts under its byte, depth and token ceilings. No guest code runs while
// walking the graph, and typed JSON calls retain the serial fallback guard.
func encodeTypedJSONCall(try bool) builtin {
	name := "json.Encode"
	if try {
		name = "json.TryEncode"
	}
	return func(m *machine, at token.Pos, args []any) any {
		if len(args) != 2 {
			panic(wrongArgumentCount(at, name, 2, len(args)))
		}
		target, ok := args[1].(*typedJSONShape)
		if !ok || target == nil {
			panic(&token.Diagnostic{At: at, Code: token.InvalidJSONTarget, Message: "typed JSON target must be a statically resolved contract"})
		}
		e := typedJSONEncoder{m: m, at: at}
		e.value(args[0], target, 0)
		if len(e.errors) != 0 {
			f := &inputFailure{
				code: "invalid_shape", message: fmt.Sprintf("value does not match %s: %d validation error(s)", typedJSONShapeLabel(target), len(e.errors)),
				details: &e.errors[0], moreDetails: e.errors[1:], detailsTruncated: e.truncated,
			}
			if try {
				return inputResult{failure: f}
			}
			diag := &token.Diagnostic{At: at, Code: token.InvalidJSONShape, Message: f.message}
			for _, x := range e.errors {
				detail := fmt.Sprintf("%s at value JSON Pointer %q: expected %s, got %s", x.message, x.path, x.expected, x.actual)
				if x.pathTruncated {
					detail += " (path truncated)"
				}
				diag.Details = append(diag.Details, detail)
			}
			if e.truncated {
				diag.Details = append(diag.Details, "additional validation errors omitted")
			}
			panic(diag)
		}
		// Meter the final ownership copy. Nothing is published before success.
		m.charge(at, 1+(len(e.data)+15)/16)
		out := string(e.data)
		if try {
			return inputResult{value: out}
		}
		return out
	}
}

type typedJSONEncoder struct {
	m         *machine
	at        token.Pos
	data      []byte
	tokens    int
	path      []documentPathPart
	errors    []documentDiagnostic
	truncated bool
}

func (e *typedJSONEncoder) limit(message string) {
	panic(&token.Diagnostic{At: e.at, Code: token.JSONDocumentLimit, Message: message})
}

func (e *typedJSONEncoder) token() {
	e.m.step(e.at)
	if e.tokens == maxDocumentTokens {
		e.limit("typed JSON output exceeds token limit")
	}
	e.tokens++
}

func (e *typedJSONEncoder) reserve(n int) {
	if n > sourceLimit-len(e.data) {
		e.limit("typed JSON output exceeds 1 MiB")
	}
	e.m.charge(e.at, (n+15)/16)
	needed := len(e.data) + n
	if needed > cap(e.data) {
		// Bound both the logical output and its backing storage; charge each
		// growth copy before allocating, even for an ultimately invalid value.
		e.m.charge(e.at, 1+(len(e.data)+15)/16)
		capacity := min(sourceLimit, max(needed, max(256, 2*cap(e.data))))
		next := make([]byte, len(e.data), capacity)
		copy(next, e.data)
		e.data = next
	}
}
func (e *typedJSONEncoder) write(s string) {
	e.reserve(len(s))
	e.data = append(e.data, s...)
}
func (e *typedJSONEncoder) byte(c byte) {
	e.reserve(1)
	e.data = append(e.data, c)
}
func (e *typedJSONEncoder) invalid(code, expected, actual, message string) {
	e.m.charge(e.at, 0)
	if len(e.errors) >= maxTypedJSONErrors {
		e.truncated = true
		return
	}
	path, truncated := boundedJSONPointer(e.path)
	e.m.charge(e.at, 1+(len(path)+15)/16)
	// A guest value has no source document byte range.
	e.errors = append(e.errors, documentDiagnostic{code: code, path: path, pathTruncated: truncated, expected: expected, actual: actual, message: message, start: -1, end: -1})
}
func (e *typedJSONEncoder) wrong(s *typedJSONShape, v any) {
	actual := contractKind(v)
	switch x := v.(type) {
	case *recordValue:
		if x != nil {
			actual = x.kind.updateLabel()
		}
	case *enumValue:
		if x != nil {
			actual = x.kind.label()
		}
	}
	if actual == "" {
		actual = typeName(v)
	}
	e.invalid("wrong_kind", typedJSONShapeLabel(s), actual, "unexpected Nutria value kind")
}

// Stable JSON escapes, including HTML-sensitive characters and line separators.
// No replacement of invalid UTF-8 or Go-version-dependent escaping.
func typedJSONEscape(r rune) string {
	switch r {
	case '"':
		return `\"`
	case '\\':
		return `\\`
	case '\b':
		return `\b`
	case '\f':
		return `\f`
	case '\n':
		return `\n`
	case '\r':
		return `\r`
	case '\t':
		return `\t`
	case '<':
		return `\u003c`
	case '>':
		return `\u003e`
	case '&':
		return `\u0026`
	case 0x2028:
		return `\u2028`
	case 0x2029:
		return `\u2029`
	}
	return ""
}

// Check the exact escaped size before allocation. Long scans are charged in
// advance, with cancellation checkpoints; the output is separately metered.
func (e *typedJSONEncoder) quoted(s string) bool {
	if len(s) > sourceLimit-2 {
		e.limit("typed JSON string exceeds output limit")
	}
	e.m.charge(e.at, 1+(len(s)+15)/16)
	if !utf8.ValidString(s) {
		e.invalid("invalid_utf8", "valid Unicode string", "invalid UTF-8", "string is not valid UTF-8")
		return false
	}
	size := len(s) + 2
	lastCheck := 0
	for i, r := range s {
		if i-lastCheck >= 4096 {
			e.m.charge(e.at, 0)
			lastCheck = i
		}
		if esc := typedJSONEscape(r); esc != "" {
			size += len(esc) - utf8.RuneLen(r)
		} else if r < 0x20 {
			size += 5
		}
		if size > sourceLimit-len(e.data) {
			e.limit("typed JSON output exceeds 1 MiB")
		}
	}
	e.reserve(size)
	e.data = append(e.data, '"')
	// Every escape expands the original UTF-8 bytes. Exact equality
	// proves no escaping is necessary; avoid scanning the string again.
	if size == len(s)+2 {
		e.data = append(e.data, s...)
		e.data = append(e.data, '"')
		e.m.charge(e.at, 0)
		return true
	}
	start := 0
	lastCheck = 0
	const hex = "0123456789abcdef"
	for i, r := range s {
		if i-lastCheck >= 4096 {
			e.m.charge(e.at, 0)
			lastCheck = i
		}
		esc := typedJSONEscape(r)
		if esc == "" && r >= 0x20 {
			continue
		}
		e.data = append(e.data, s[start:i]...)
		if esc != "" {
			e.data = append(e.data, esc...)
		} else {
			e.data = append(e.data, '\\', 'u', '0', '0', hex[byte(r)>>4], hex[byte(r)&15])
		}
		start = i + utf8.RuneLen(r)
	}
	e.data = append(e.data, s[start:]...)
	e.data = append(e.data, '"')
	return true
}
func (e *typedJSONEncoder) value(v any, s *typedJSONShape, depth int) {
	if e.truncated {
		return
	}
	e.token()
	if depth > maxDocumentDepth {
		e.limit("typed JSON output exceeds nesting limit")
	}
	if v == nil {
		if !s.nullable {
			e.wrong(s, v)
			return
		}
		e.write("null")
		return
	}
	if s.record != nil {
		x, ok := v.(*recordValue)
		if !ok || x == nil || x.kind != s.record || len(x.values) != len(s.record.fields) {
			e.wrong(s, v)
			return
		}
		e.byte('{')
		for i, f := range s.record.fields {
			if e.truncated {
				break
			}
			if i > 0 {
				e.byte(',')
			}
			e.token()
			key := f.Name.Text
			e.path = append(e.path, documentPathPart{key: key})
			e.quoted(key)
			e.byte(':')
			e.value(x.values[i], typedJSONFieldShape(s.record, i), depth+1)
			e.path = e.path[:len(e.path)-1]
		}
		e.byte('}')
		return
	}
	if s.enum != nil {
		x, ok := v.(*enumValue)
		if !ok || x == nil || x.kind != s.enum || s.enum.variants[x.name.Text] != x {
			e.wrong(s, v)
			return
		}
		e.quoted(x.name.Text)
		return
	}
	switch s.kind {
	case "Bool":
		if x, ok := v.(bool); ok {
			if x {
				e.write("true")
			} else {
				e.write("false")
			}
			return
		}
	case "String":
		if x, ok := v.(string); ok {
			e.quoted(x)
			return
		}
	case "Int":
		if x, ok := v.(int64); ok {
			e.intValue(x)
			return
		}
	case "Float":
		if x, ok := v.(float64); ok {
			e.floatValue(x)
			return
		}
	case "List":
		if x, ok := v.(*list); ok && x != nil {
			if x.length() > maxDocumentTokens-e.tokens {
				e.limit("typed JSON output exceeds token limit")
			}
			e.byte('[')
			if numericStorageEnabled {
				if raw := x.rawNumbers(); raw != nil &&
					s.elem.record == nil && s.elem.enum == nil &&
					(raw.kind == loopInt && s.elem.kind == "Int" || raw.kind == loopFloat && s.elem.kind == "Float") {
					e.compactNumbers(raw, depth+1)
					e.byte(']')
					return
				}
			}
			for i := 0; i < x.length() && !e.truncated; i++ {
				if i > 0 {
					e.byte(',')
				}
				e.path = append(e.path, documentPathPart{array: true, index: i})
				e.value(x.item(i), s.elem, depth+1)
				e.path = e.path[:len(e.path)-1]
			}
			e.byte(']')
			return
		}
	case "Dict":
		if x, ok := v.(*ordered); ok && x != nil && !x.set {
			if len(x.keys) > (maxDocumentTokens-e.tokens)/2 {
				e.limit("typed JSON output exceeds token limit")
			}
			e.byte('{')
			for i, k := range x.keys {
				if e.truncated {
					break
				}
				if i > 0 {
					e.byte(',')
				}
				e.token()
				key, ok := k.(string)
				if !ok {
					e.invalid("invalid_key", "String dictionary key", contractActual(k), "dictionary key is not a String")
					continue
				}
				// Invalid key encodings are reported at the parent: a valid
				// JSON Pointer cannot identify a non-Unicode key.
				if !e.quoted(key) {
					continue
				}
				e.path = append(e.path, documentPathPart{key: key})
				e.byte(':')
				e.value(x.items[k], s.elem, depth+1)
				e.path = e.path[:len(e.path)-1]
			}
			e.byte('}')
			return
		}
	}
	e.wrong(s, v)
}

// These scalar emitters are shared by boxed and compact lists. Value-token
// billing, depth checks, paths, nonfinite errors, and output metering stay
// identical across both representations.
func (e *typedJSONEncoder) intValue(x int64) {
	var buf [24]byte
	e.write(string(strconv.AppendInt(buf[:0], x, 10)))
}
func (e *typedJSONEncoder) floatValue(x float64) {
	if math.IsInf(x, 0) || math.IsNaN(x) {
		e.invalid("number_not_representable", "finite Float", "nonfinite Float", "JSON cannot represent nonfinite numbers")
		return
	}
	var buf [32]byte
	raw := strconv.AppendFloat(buf[:0], x, 'g', -1, 64)
	// Preserve a Float marker for generic JSON readers, including -0.
	marker := false
	for _, c := range raw {
		if c == '.' || c == 'e' || c == 'E' {
			marker = true
			break
		}
	}
	if !marker {
		raw = append(raw, '.', '0')
	}
	e.write(string(raw))
}
func (e *typedJSONEncoder) compactNumbers(raw *numericListBacking, depth int) {
	for i, bits := range raw.bits {
		if e.truncated {
			break
		}
		if i > 0 {
			e.byte(',')
		}
		e.path = append(e.path, documentPathPart{array: true, index: i})
		e.token()
		if depth > maxDocumentDepth {
			e.limit("typed JSON output exceeds nesting limit")
		}
		if raw.kind == loopInt {
			e.intValue(int64(bits))
		} else {
			e.floatValue(math.Float64frombits(bits))
		}
		e.path = e.path[:len(e.path)-1]
	}
}
