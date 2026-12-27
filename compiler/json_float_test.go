package compiler

import (
	"encoding/json"
	"math"
	"reflect"
	"testing"

	"github.com/nutria-lang/nutriac/token"
)

func TestJSONPreservesNumericTypeAcrossRoundTrip(t *testing.T) {
	m := &machine{}
	at := token.Pos{File: "fixture", Line: 1, Column: 1}
	dumps := jsonModule().native["Dumps"]
	loads := jsonModule().native["Loads"]
	for _, v := range []any{
		int64(1), int64(-1), int64(math.MaxInt64), float64(1), float64(-1),
		float64(0), math.Copysign(0, -1), float64(1.25), float64(1e20),
		math.SmallestNonzeroFloat64, math.MaxFloat64,
	} {
		data := dumps(m, at, []any{v}).(string)
		if !json.Valid([]byte(data)) {
			t.Errorf("invalid JSON %q", data)
		}
		read := loads(m, at, []any{data})
		if reflect.TypeOf(read) != reflect.TypeOf(v) || read != v {
			t.Errorf("%T(%v) -> %q -> %T(%v)", v, v, data, read, read)
		}
		if x, ok := v.(float64); ok && x == 0 {
			got, ok := read.(float64)
			if !ok || math.Signbit(x) != math.Signbit(got) {
				t.Errorf("lost sign of zero: %q", data)
			}
		}
	}
	d := newOrdered(false)
	d.put("v", &list{boxed: []any{float64(1), int64(1), math.Copysign(0, -1)}})
	if got := dumps(m, at, []any{d}); got != `{"v":[1.0,1,-0.0]}` {
		t.Fatalf("unexpected nested JSON: %v", got)
	}
}
