//go:build nutria_experimental_typed_loop && !nutria_experimental_parallel

package compiler

import (
	"math"
	"reflect"
	"testing"
)

func dictSumTestList(values ...any) *list {
	xs := &list{}
	for _, value := range values {
		d := newOrdered(false)
		d.put("cents", value)
		xs.items = append(xs.items, d)
	}
	return xs
}

func TestTypedDictListSumParity(t *testing.T) {
	for _, body := range []string{"total += order[\"cents\"]", "total = total + order[\"cents\"]", "total = order[\"cents\"] + total"} {
		t.Run(body, func(t *testing.T) {
			for _, c := range []struct {
				name  string
				seed  any
				items []any
			}{
				{"int", int64(0), []any{int64(10), int64(-20), int64(30)}},
				{"float", float64(0), []any{float64(1e16), float64(1), float64(-1e16)}},
				{"zero", math.Copysign(0, -1), []any{math.Copysign(0, -1), math.Copysign(0, -1)}},
				{"overflow", int64(0), []any{int64(1), int64(math.MaxInt64), int64(-1)}},
				{"float overflow", float64(0), []any{math.MaxFloat64, math.MaxFloat64}},
				{"mixed", int64(0), []any{int64(1), float64(2)}},
			} {
				t.Run(c.name, func(t *testing.T) {
					m, run := typedLoopRunner(t, "pkg main\nfun Work(xs, seed) { let total = seed; for order := xs { "+body+" }; ret total }")
					xs := dictSumTestList(c.items...)
					want, fail := loopCapture(run, xs, c.seed)
					steps := m.steps
					m.typedLoopMode = true
					got, err := loopCapture(run, xs, c.seed)
					if !loopSame(got, want) || !reflect.DeepEqual(err, fail) || m.steps != steps || xs.iterating != 0 || (fail == nil) != (m.typedLoopListHits == 1) {
						t.Fatalf("value, steps, error, or hit differs: %v/%v; %v/%v; %d/%d hits=%d", got, want, err, fail, m.steps, steps, m.typedLoopListHits)
					}
					for limit := 0; limit <= steps+2; limit++ {
						m.stepBudgetDelta = limit - DefaultRunSteps
						m.typedLoopMode = false
						want, fail := loopCapture(run, xs, c.seed)
						n := m.steps
						m.typedLoopMode = true
						got, err := loopCapture(run, xs, c.seed)
						if !loopSame(got, want) || !reflect.DeepEqual(err, fail) || n != m.steps || xs.iterating != 0 {
							t.Fatalf("budget %d: parity failed", limit)
						}
					}
				})
			}
		})
	}
}

func TestTypedDictListSumDynamicFallback(t *testing.T) {
	m, run := typedLoopRunner(t, `pkg main
fun Work(xs) { let total = 0; for order := xs { total += order["cents"] }; ret total }`)
	xs := dictSumTestList(int64(1), int64(2), int64(3))
	m.typedLoopMode = true
	if got := run(xs); got != int64(6) || m.typedLoopListHits != 1 {
		t.Fatal("initial dictionary path did not specialize")
	}
	for _, wrong := range []any{newOrdered(false), newOrdered(true), int64(2), &list{items: []any{int64(2)}}} {
		old := xs.items[2]
		xs.items[2] = wrong
		m.typedLoopMode = false
		want, fail := loopCapture(run, xs)
		steps := m.steps
		m.typedLoopMode = true
		hits := m.typedLoopListHits
		got, err := loopCapture(run, xs)
		if !loopSame(got, want) || !reflect.DeepEqual(err, fail) || steps != m.steps || m.typedLoopListHits != hits || xs.iterating != 0 {
			t.Fatal("late invalid dictionary did not replay")
		}
		xs.items[2] = old
	}
	// Same dictionary object: updates must be visible on the next call.
	xs.items[2].(*ordered).put("cents", int64(10))
	if got := run(xs); got != int64(13) {
		t.Fatal("cached dictionary value")
	}
}

func TestTypedDictListSumOtherBodiesFallback(t *testing.T) {
	for _, body := range []string{
		"total += order[key]",
		"total += order[\"cents\"] * 2",
		"total += order[\"cents\"]; total += 1",
		"if order[\"cents\"] > 0 { total += order[\"cents\"] }",
		"order[\"cents\"] += 1; total += order[\"cents\"]",
	} {
		t.Run(body, func(t *testing.T) {
			m, run := typedLoopRunner(t, "pkg main\nfun Work(xs, key) { let total = 0; for order := xs { "+body+" }; ret total }")
			a, b := dictSumTestList(int64(1), int64(2)), dictSumTestList(int64(1), int64(2))
			want, fail := loopCapture(run, a, "cents")
			steps := m.steps
			m.typedLoopMode = true
			got, err := loopCapture(run, b, "cents")
			if !loopSame(got, want) || !reflect.DeepEqual(err, fail) || steps != m.steps || m.typedLoopListHits != 0 || !reflect.DeepEqual(a, b) {
				t.Fatal("unsupported body changed")
			}
		})
	}
}

func TestTypedDictListSumThreshold(t *testing.T) {
	m, run := typedLoopRunner(t, `pkg main
fun Work(xs) { let total = 0; for order := xs { total += order["cents"] }; ret total }`)
	m.typedLoopMode = true
	m.typedLoopBypassThreshold = false
	for _, n := range []int{0, typedLoopMinIterations - 1, typedLoopMinIterations, typedLoopMinIterations + 1} {
		vals := make([]any, n)
		for i := range vals {
			vals[i] = int64(i + 1)
		}
		xs := dictSumTestList(vals...)
		m.typedLoopMode = false
		want := run(xs)
		steps := m.steps
		m.typedLoopMode = true
		hits := m.typedLoopListHits
		if got := run(xs); got != want || m.steps != steps || (m.typedLoopListHits > hits) != (n >= typedLoopMinIterations) {
			t.Fatal("threshold or parity failure")
		}
	}
}
