package compiler

import (
	"fmt"
	"math"
	"reflect"
	"strings"
	"testing"

	"github.com/nutria-lang/nutriac/token"
)

func TestJSONDecodedObjectOrderAndMutation(t *testing.T) {
	at := token.Pos{File: "fixture.nutria", Line: 1, Column: 1}
	m := machine{}
	v := m.decodeJSON(at, []byte(`[{},{"é":null},{"b":1.0,"a":-0.0},{"b":1},{"nested":{"z":[true,null],"a":{}}}]`)).(*list)
	empty := v.items[0].(*ordered)
	if len(empty.keys) != 0 || len(empty.items) != 0 || empty.set {
		t.Fatal("empty object shape changed")
	}
	one := v.items[1].(*ordered)
	if !reflect.DeepEqual(one.keys, []any{"é"}) {
		t.Fatalf("single key changed: %v", one.keys)
	}
	if value, ok := one.items["é"]; !ok || value != nil {
		t.Fatal("null value absent")
	}
	x, y := v.items[2].(*ordered), v.items[3].(*ordered)
	if x == y || !reflect.DeepEqual(x.keys, []any{"b", "a"}) || x.items["b"] != float64(1) || y.items["b"] != int64(1) || !math.Signbit(x.items["a"].(float64)) {
		t.Fatal("order, type, object isolation, or negative zero changed")
	}
	nested := v.items[4].(*ordered).items["nested"].(*ordered)
	if !reflect.DeepEqual(nested.keys, []any{"z", "a"}) || !reflect.DeepEqual(nested.items["z"].(*list).items, []any{true, nil}) {
		t.Fatal("nested object changed")
	}
	x.put("b", int64(3))
	x.put("c", "new")
	empty.put("a", int64(5))
	if !reflect.DeepEqual(x.keys, []any{"b", "a", "c"}) || x.items["b"] != int64(3) || x.items["c"] != "new" || y.items["b"] != int64(1) || len(y.keys) != 1 || empty.items["a"] != int64(5) {
		t.Fatal("decoded dictionary mutation or isolation changed")
	}
	if m.steps != 15 {
		t.Fatalf("billed steps: %d", m.steps)
	}
}

func TestJSONDecodedWideObjectOrder(t *testing.T) {
	var raw strings.Builder
	var want []any
	raw.WriteByte('{')
	for i := 0; i < 256; i++ {
		k := fmt.Sprintf("key_%03d", 255-i)
		if i > 0 {
			raw.WriteByte(',')
		}
		fmt.Fprintf(&raw, "%q:%d", k, i)
		want = append(want, k)
	}
	raw.WriteByte('}')
	m := machine{}
	v := m.decodeJSON(token.Pos{}, []byte(raw.String())).(*ordered)
	if !reflect.DeepEqual(v.keys, want) || len(v.items) != len(want) || m.steps != 257 {
		t.Fatal("wide object order, length or step accounting changed")
	}
	for i, k := range want {
		if v.items[k] != int64(i) {
			t.Fatalf("key %q: %v", k, v.items[k])
		}
	}
}

func TestJSONDecodedDuplicatePrecedesChild(t *testing.T) {
	at := token.Pos{File: "fixture.nutria", Line: 1, Column: 1}
	for _, tc := range []struct {
		raw         string
		streamSteps int
	}{
		{`{"cents":null,"\u0063ents":1e9999}`, 5},
		{`{"cents":null,"cents":`, 4},
	} {
		raw := tc.raw
		m := machine{}
		res := captureInput(func() any { return m.decodeJSON(at, []byte(raw)) })
		if res.failure == nil || res.failure.code != "invalid_json" || res.failure.message != "duplicate JSON object key" || m.steps != 2 {
			t.Fatalf("bulk duplicate precedence: %+v steps=%d", res.failure, m.steps)
		}
		m = machine{input: strings.NewReader("[" + raw + "]")}
		var results []inputResult
		m.loopStdinJSONItems(jsonStdinItems{path: []jsonItemPart{{array: true}}, at: at}, func(r inputResult) bool {
			results = append(results, r)
			return false
		})
		if len(results) != 1 || results[0].failure == nil || results[0].failure.code != "invalid_json" || results[0].failure.message != "duplicate JSON object key" || m.steps != tc.streamSteps {
			t.Fatalf("stream duplicate precedence for %q: %+v steps=%d", raw, results, m.steps)
		}
	}
}
