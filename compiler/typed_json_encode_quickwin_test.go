//go:build nutria_experimental_typed_json && nutria_experimental_numeric_storage

package compiler

import (
	"math"
	"reflect"
	"strings"
	"testing"

	"github.com/nutria-lang/nutriac/token"
)

func BenchmarkTypedJSONEncodeQuickwins(b *testing.B) {
	at := token.Pos{}
	n := 53940
	ints := make([]uint64, n)
	floats := make([]uint64, n)
	for i := range ints {
		ints[i] = uint64(i + 1000)
		floats[i] = math.Float64bits(float64(i) + 0.5)
	}
	for _, tc := range []struct {
		name  string
		v     any
		shape *typedJSONShape
	}{
		{"compact-int", newNumericList(loopInt, ints), &typedJSONShape{kind: "List", elem: &typedJSONShape{kind: "Int"}}},
		{"compact-float", newNumericList(loopFloat, floats), &typedJSONShape{kind: "List", elem: &typedJSONShape{kind: "Float"}}},
		{"plain-string-100k", strings.Repeat("Nutria automation ", 6000), &typedJSONShape{kind: "String"}},
		{"escaped-string-100k", strings.Repeat("Nutria <automation>\n", 4800), &typedJSONShape{kind: "String"}},
	} {
		b.Run(tc.name, func(b *testing.B) {
			m := &machine{stepBudgetDelta: 10 * DefaultRunSteps}
			args := []any{tc.v, tc.shape}
			fn := encodeTypedJSONCall(false)
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				m.steps = 0
				documentBenchSink = fn(m, at, args)
			}
			b.StopTimer()
			b.ReportMetric(float64(m.steps), "steps/op")
		})
	}
}

func TestTypedJSONEncodeCompactParity(t *testing.T) {
	for _, tc := range []struct {
		name   string
		kind   loopType
		bits   []uint64
		target string
	}{
		{"int", loopInt, []uint64{0, 1, 1 << 63, ^uint64(0), math.MaxInt64}, "Int"},
		{"float", loopFloat, []uint64{0, 1 << 63, math.Float64bits(0.1), math.Float64bits(math.MaxFloat64), 1}, "Float"},
		{"nonfinite", loopFloat, []uint64{math.Float64bits(math.Inf(1)), math.Float64bits(math.NaN()), 0}, "Float"},
		{"mismatch", loopInt, []uint64{7, 8, 9}, "Float"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			boxed := &list{boxed: make([]any, len(tc.bits))}
			for i, bits := range tc.bits {
				boxed.boxed[i] = boxNumeric(tc.kind, bits)
			}
			compact := newNumericList(tc.kind, append([]uint64(nil), tc.bits...))
			for _, nullable := range []bool{false, true} {
				shape := &typedJSONShape{kind: "List", elem: &typedJSONShape{kind: tc.target, nullable: nullable}}
				for _, try := range []bool{false, true} {
					fn := encodeTypedJSONCall(try)
					run := func(v *list, budget int) (any, any, int) {
						m := &machine{stepBudgetDelta: budget - DefaultRunSteps}
						got, err := captureJSON91(func() any { return fn(m, token.Pos{}, []any{v, shape}) })
						return got, err, m.steps
					}
					want, werr, steps := run(boxed, DefaultRunSteps)
					got, err, actual := run(compact, DefaultRunSteps)
					if !reflect.DeepEqual(want, got) || !reflect.DeepEqual(werr, err) || steps != actual {
						t.Fatalf("boxed %v %v %d; compact %v %v %d", want, werr, steps, got, err, actual)
					}
					// Every cutoff, not just final totals, has the same
					// error precedence and the same consumed budget.
					for budget := 0; budget <= steps; budget++ {
						want, werr, steps := run(boxed, budget)
						got, err, actual := run(compact, budget)
						if !reflect.DeepEqual(want, got) || !reflect.DeepEqual(werr, err) || steps != actual {
							t.Fatalf("budget=%d: boxed %v %v %d; compact %v %v %d", budget, want, werr, steps, got, err, actual)
						}
					}
				}
			}
			if compact.rawNumbers() == nil || !reflect.DeepEqual(compact.rawNumbers().bits, tc.bits) {
				t.Fatal("encoder mutated compact backing")
			}
		})
	}
}
