package compiler

import (
	"encoding/json"
	"math"
	"slices"
	"strconv"
	"unicode/utf8"

	"github.com/nutria-lang/nutriac/token"
)

func (m *machine) encodeJSON(at token.Pos, v any) string {
	budget := sourceLimit
	// Validate in original iteration order before sorting any dictionary
	// keys. This retains failure precedence and the exact billed steps.
	m.validateJSONOutput(at, v, 0, &budget, make(map[any]bool))
	var small [256]byte
	data := small[:0]
	// The validation budget already approximates the size of the value.
	// Reserve one bounded output buffer for larger inputs instead of
	// growing it repeatedly; escaping can still expand the output.
	if used := sourceLimit - budget; used > len(small) {
		data = make([]byte, 0, min(used+used/2, sourceLimit))
	}
	data = m.appendJSON(at, data, v)
	if len(data) > sourceLimit {
		m.fail(at, "JSON output exceeds size limit")
	}
	return string(data)
}

func (m *machine) validateJSONOutput(at token.Pos, v any, depth int, budget *int, active map[any]bool) {
	m.step(at)
	if depth > 128 {
		m.fail(at, "JSON nesting limit exceeded")
	}
	*budget -= 8
	if s, ok := v.(string); ok {
		*budget -= len(s)
	}
	if *budget < 0 {
		m.fail(at, "JSON value exceeds size limit")
	}
	switch v.(type) {
	case *list, *ordered:
		if active[v] {
			m.fail(at, "cannot encode cyclic collection as JSON")
		}
		active[v] = true
		defer delete(active, v)
	}
	switch x := v.(type) {
	case nil, bool, int64, string, float64:
		// Non-finite values are rejected in sorted serialization order,
		// after all structural and resource validation has succeeded.
	case *list:
		if x.length() > *budget/8 {
			m.fail(at, "JSON value exceeds size limit")
		}
		if numericStorageEnabled && x.rawNumbers() != nil && depth < 128 {
			// Every raw element is a finite scalar: retain the per-element
			// cancellation and step checkpoints without allocating boxes.
			for i := 0; i < x.length(); i++ {
				m.step(at)
				*budget -= 8
			}
			return
		}
		for i := 0; i < x.length(); i++ {
			y := x.item(i)
			m.validateJSONOutput(at, y, depth+1, budget, active)
		}
	case *ordered:
		if x.set {
			m.fail(at, "sets cannot be encoded as JSON")
		}
		if len(x.keys) > *budget/8 {
			m.fail(at, "JSON value exceeds size limit")
		}
		for _, k := range x.keys {
			key, ok := k.(string)
			if !ok {
				m.fail(at, "JSON dictionary keys must be strings")
			}
			*budget -= len(key)
			m.validateJSONOutput(at, x.items[k], depth+1, budget, active)
		}
	default:
		m.fail(at, "cannot encode %s as JSON", typeName(v))
	}
}

// appendJSON is called only after validation. No language operations run
// between the two passes, so values cannot be modified by guest code.
func (m *machine) appendJSON(at token.Pos, dst []byte, v any) []byte {
	switch x := v.(type) {
	case nil:
		return append(dst, "null"...)
	case bool:
		return strconv.AppendBool(dst, x)
	case int64:
		return strconv.AppendInt(dst, x, 10)
	case string:
		return appendJSONString(dst, x)
	case float64:
		if math.IsNaN(x) || math.IsInf(x, 0) {
			_, err := json.Marshal(x)
			m.fail(at, "cannot encode JSON: %v", err)
		}
		start := len(dst)
		dst = strconv.AppendFloat(dst, x, 'g', -1, 64)
		// Match floatText: keep a decimal or exponent marker for Floats.
		for _, c := range dst[start:] {
			if c == '.' || c == 'e' || c == 'E' {
				return dst
			}
		}
		return append(dst, '.', '0')
	case *list:
		dst = append(dst, '[')
		if numericStorageEnabled {
			if raw := x.rawNumbers(); raw != nil {
				for i, bits := range raw.bits {
					if i > 0 {
						dst = append(dst, ',')
					}
					if raw.kind == loopInt {
						dst = strconv.AppendInt(dst, int64(bits), 10)
					} else {
						start := len(dst)
						dst = strconv.AppendFloat(dst, math.Float64frombits(bits), 'g', -1, 64)
						hasMarker := false
						for _, c := range dst[start:] {
							if c == '.' || c == 'e' || c == 'E' {
								hasMarker = true
								break
							}
						}
						if !hasMarker {
							dst = append(dst, '.', '0')
						}
					}
				}
				return append(dst, ']')
			}
		}
		for i := 0; i < x.length(); i++ {
			y := x.item(i)
			if i > 0 {
				dst = append(dst, ',')
			}
			dst = m.appendJSON(at, dst, y)
		}
		return append(dst, ']')
	case *ordered:
		// JSON output has always sorted raw string keys; input iteration
		// order and the dictionary itself must not be modified.
		var small [8]string
		keys := small[:0]
		if len(x.keys) > len(small) {
			keys = make([]string, 0, len(x.keys))
		}
		for _, k := range x.keys {
			keys = append(keys, k.(string))
		}
		slices.Sort(keys)
		dst = append(dst, '{')
		for i, key := range keys {
			if i > 0 {
				dst = append(dst, ',')
			}
			dst = appendJSONString(dst, key)
			dst = append(dst, ':')
			dst = m.appendJSON(at, dst, x.items[key])
		}
		return append(dst, '}')
	default:
		// Unreachable for validated values.
		m.fail(at, "cannot encode %s as JSON", typeName(v))
		return dst
	}
}

// appendJSONString handles ordinary text and the common, stable escapes.
// Rare control characters and invalid UTF-8 use encoding/json: exact
// escaping differs across supported Go versions. Escaping does not change
// key ordering, which is based on the original strings.
func appendJSONString(dst []byte, s string) []byte {
	originalLen := len(dst)
	dst = append(dst, '"')
	start := 0
	for i := 0; i < len(s); {
		c := s[i]
		if c < utf8.RuneSelf {
			if c >= 0x20 && c != '"' && c != '\\' && c != '<' && c != '>' && c != '&' {
				i++
				continue
			}
			escape := ""
			switch c {
			case '"':
				escape = `\"`
			case '\\':
				escape = `\\`
			case '\n':
				escape = `\n`
			case '\r':
				escape = `\r`
			case '\t':
				escape = `\t`
			case '<':
				escape = `\u003c`
			case '>':
				escape = `\u003e`
			case '&':
				escape = `\u0026`
			default:
				if c < 0x20 {
					quoted, _ := json.Marshal(s) // string marshaling cannot fail
					return append(dst[:originalLen], quoted...)
				}
			}
			if escape != "" {
				dst = append(dst, s[start:i]...)
				dst = append(dst, escape...)
				start = i + 1
			}
			i++
			continue
		}
		r, n := utf8.DecodeRuneInString(s[i:])
		if r == utf8.RuneError && n == 1 {
			quoted, _ := json.Marshal(s)
			return append(dst[:originalLen], quoted...)
		}
		if r == 0x2028 || r == 0x2029 {
			dst = append(dst, s[start:i]...)
			if r == 0x2028 {
				dst = append(dst, `\u2028`...)
			} else {
				dst = append(dst, `\u2029`...)
			}
			start = i + n
		}
		i += n
	}
	dst = append(dst, s[start:]...)
	return append(dst, '"')
}
