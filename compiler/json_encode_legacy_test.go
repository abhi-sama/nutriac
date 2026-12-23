package compiler

import (
	"encoding/json"
	"math"

	"github.com/nutria-lang/nutriac/token"
)

func legacyEncodeJSON(m *machine, at token.Pos, v any) string {
	budget := sourceLimit
	data, err := json.Marshal(m.legacyJSONValue(at, v, 0, &budget, make(map[any]bool)))
	if err != nil {
		m.fail(at, "cannot encode JSON: %v", err)
	}
	if len(data) > sourceLimit {
		m.fail(at, "JSON output exceeds size limit")
	}
	return string(data)
}

// The v0.48.0 encoder is retained only as a differential test oracle.
func (m *machine) legacyJSONValue(at token.Pos, v any, depth int, budget *int, active map[any]bool) any {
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
	case nil, bool, int64, string:
		return x
	case float64:
		if math.IsNaN(x) || math.IsInf(x, 0) {
			return x // let json.Marshal reject non-finite values
		}
		return json.Number(floatText(x))
	case *list:
		if len(x.items) > *budget/8 {
			m.fail(at, "JSON value exceeds size limit")
		}
		out := make([]any, len(x.items))
		for i, y := range x.items {
			out[i] = m.legacyJSONValue(at, y, depth+1, budget, active)
		}
		return out
	case *ordered:
		if x.set {
			m.fail(at, "sets cannot be encoded as JSON")
		}
		if len(x.keys) > *budget/8 {
			m.fail(at, "JSON value exceeds size limit")
		}
		out := make(map[string]any, len(x.keys))
		for _, k := range x.keys {
			key, ok := k.(string)
			if !ok {
				m.fail(at, "JSON dictionary keys must be strings")
			}
			*budget -= len(key)
			out[key] = m.legacyJSONValue(at, x.items[k], depth+1, budget, active)
		}
		return out
	default:
		m.fail(at, "cannot encode %s as JSON", typeName(v))
	}
	return nil
}
