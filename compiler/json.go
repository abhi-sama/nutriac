package compiler

import (
	"bytes"
	"encoding/json"
	"io"
	"unicode/utf8"

	"github.com/nutria-lang/nutriac/token"
)

func jsonModule() *module {
	return registerTypedJSON(registerJSONPath(&module{name: "json", native: map[string]builtin{
		"TryStdinItems": (*machine).tryStdinJSONItems,
		"Load": func(m *machine, at token.Pos, args []any) any {
			return m.loadJSONResult(at, args, "json.Load").requireValue(m, at)
		},
		"TryLoad": func(m *machine, at token.Pos, args []any) any {
			return m.loadJSONResult(at, args, "json.TryLoad")
		},
		"Loads": func(m *machine, at token.Pos, args []any) any {
			if len(args) != 1 {
				m.fail(at, "json.Loads expects one string")
			}
			s, ok := args[0].(string)
			if !ok {
				m.fail(at, "json.Loads expects a string")
			}
			r := captureInput(func() any { return m.decodeJSON(at, []byte(s)) })
			return r.requireValue(m, at)
		},
		"Dumps": func(m *machine, at token.Pos, args []any) any {
			if len(args) != 1 {
				m.fail(at, "json.Dumps expects one value")
			}
			return m.encodeJSON(at, args[0])
		},
	}}))
}
func (m *machine) decodeJSON(at token.Pos, data []byte) any {
	if len(data) > sourceLimit {
		m.fail(at, "JSON input exceeds size limit")
	}
	if len(data) >= 64 {
		if out := m.decodeFlatJSONNumbers(at, data); out != nil {
			return out
		}
	}
	// Go's decoder would silently replace either of these with U+FFFD.
	if !utf8.Valid(data) {
		failInput("invalid_json", "JSON must be valid UTF-8")
	}
	if i := new(surrogateScanner).scan(data); i >= 0 {
		// Only on the invalid-escape path, find the first JSON value's end.
		// A surrogate in trailing content must not mask the trailing-content
		// diagnostic. Never decode a malformed first value into Nutria data.
		first := json.NewDecoder(bytes.NewReader(data))
		var raw json.RawMessage
		if err := first.Decode(&raw); err != nil || first.InputOffset() > int64(i) {
			failInput("invalid_json", unpairedSurrogate, i+1)
		}
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	value := m.jsonRead(at, dec, 0)
	if _, err := dec.Token(); err != io.EOF {
		failInput("invalid_json", "unexpected content after the JSON value")
	}
	return value
}
func (m *machine) jsonRead(at token.Pos, dec *json.Decoder, depth int) any {
	m.step(at)
	if depth > 128 {
		m.fail(at, "JSON nesting limit exceeded")
	}
	value, err := dec.Token()
	if err != nil {
		failInput("invalid_json", "invalid JSON: %v", err)
	}
	switch v := value.(type) {
	case json.Delim:
		switch v {
		case '[':
			var out []any
			for dec.More() {
				out = append(out, m.jsonRead(at, dec, depth+1))
			}
			end, err := dec.Token()
			if err != nil || end != json.Delim(']') {
				failInput("invalid_json", "invalid JSON array")
			}
			return &list{boxed: out}
		case '{':
			out := newOrdered(false)
			for dec.More() {
				key, err := dec.Token()
				_, ok := key.(string)
				if err != nil || !ok {
					failInput("invalid_json", "invalid JSON object key")
				}
				if _, ok := out.items[key]; ok {
					failInput("invalid_json", "duplicate JSON object key")
				}
				child := m.jsonRead(at, dec, depth+1)
				// The key was already checked for absence. Reuse its existing
				// boxed string and reserve small key storage only when needed.
				if len(out.keys) == 0 {
					out.keys = make([]any, 0, 2)
				}
				out.keys = append(out.keys, key)
				out.items[key] = child
			}
			end, err := dec.Token()
			if err != nil || end != json.Delim('}') {
				failInput("invalid_json", "invalid JSON object")
			}
			return out
		}
		failInput("invalid_json", "invalid JSON delimiter")
	case json.Number:
		return decodeJSONNumber(v.String())
	default:
		return value
	}
	return nil
}
