//go:build !nutria_experimental_typed_loop || nutria_experimental_parallel

package compiler

import (
	"math"
	"reflect"
	"testing"
)

const typedTransformFixture = parallelFixture + `
fun FloatSquare(x: Float) Float { return x*x }
fun FloatPredicate(x: Float) Bool { return x*x > 1.0 }
fun Polynomial(x: Int) Int { return (x*x+3*x+7)*(x+1)+x%19 }
fun Identity(x) { return x }
fun Divide(x: Int) Int { return 100/x }
fun BoolMap(x: Int) Bool { return x > 0 }
fun Constant(x: Int) Int { return 42 }
fun BoolPredicate(x: Bool) Bool { return x }
fun Unsupported(x: Int) Int { return Square(x) }
`

func typedTestItems(items []any) []any {
	if len(items) == 0 || len(items) >= 8 {
		return append([]any(nil), items...)
	}
	out := make([]any, 8)
	for i := range out {
		out[i] = items[i%len(items)]
	}
	return out
}

func TestTypedTransformParity(t *testing.T) {
	m, pkg, at := parallelMachine(t, typedTransformFixture)
	for _, tc := range []struct {
		name   string
		filter bool
		items  []any
		hit    bool
	}{
		{"Square", false, []any{int64(3), int64(2), int64(-1), int64(0)}, true},
		{"Even", true, []any{int64(3), int64(2), int64(1), int64(2), int64(4)}, true},
		{"FloatSquare", false, []any{0.0, math.Copysign(0, -1), 2.5, -3.0}, true},
		{"FloatPredicate", true, []any{0.0, math.Copysign(0, -1), 2.5, -3.0}, true},
		{"Polynomial", false, []any{int64(3), int64(2), int64(-1), int64(0)}, true},
		{"Identity", false, []any{int64(0), int64(42)}, true},
		{"BoolMap", false, []any{int64(0), int64(42)}, true},
		{"Constant", false, []any{int64(0), int64(42)}, true},
		{"Identity", false, []any{math.Copysign(0, -1), 0.0, 1.0}, true},
		{"BoolPredicate", true, []any{true, false, true}, false},
		{"Unsupported", false, []any{int64(3), int64(2)}, false},
		{"Square", false, nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			items := typedTestItems(tc.items)
			xs := &list{items: append([]any(nil), items...)}
			args := []any{xs, pkg.funcs[tc.name]}
			m.steps, m.typedTransformDisabled = 0, true
			want, err := attemptTransform(m, at, args, tc.filter, false)
			if err != nil {
				t.Fatal(err)
			}
			steps := m.steps
			for _, workers := range []int{0, 1, 2, 4, 8} {
				m.steps, m.parallelWorkers, m.typedTransformDisabled, m.typedTransformHits, m.typedTransformFallbacks = 0, workers, false, 0, 0
				got, err := attemptTransform(m, at, args, tc.filter, workers > 0)
				if err != nil || !reflect.DeepEqual(got, want) || m.steps != steps || xs.mapping != 0 || !reflect.DeepEqual(xs.items, items) {
					t.Fatalf("workers %d got=%v want=%v err=%v steps=%d/%d input=%v", workers, got, want, err, m.steps, steps, xs.items)
				}
				if (m.typedTransformHits == 1) != tc.hit || m.typedTransformFallbacks != 0 {
					t.Fatalf("workers %d hits=%d fallback=%d", workers, m.typedTransformHits, m.typedTransformFallbacks)
				}
				for i, x := range want.items {
					if f, ok := x.(float64); ok && math.Float64bits(f) != math.Float64bits(got.items[i].(float64)) {
						t.Fatal("float bits changed")
					}
				}
				if len(got.items) > 0 {
					got.items[0] = nil
					if !reflect.DeepEqual(xs.items, items) {
						t.Fatal("result aliases source")
					}
				}
			}
		})
	}
}

func TestTypedTransformFailureAndBudgetParity(t *testing.T) {
	m, pkg, at := parallelMachine(t, typedTransformFixture)
	for _, tc := range []struct {
		name   string
		filter bool
		items  []any
	}{
		{"Square", false, []any{int64(3), int64(2), int64(math.MaxInt64), int64(1)}},
		{"Square", false, []any{int64(3), int64(2), "bad", int64(1)}},
		{"Divide", false, []any{int64(5), int64(0), int64(2)}},
		{"FloatSquare", false, []any{1.0, math.MaxFloat64, 2.0}},
		{"Even", true, []any{int64(3), int64(2), int64(1), int64(0)}},
		{"Square", false, []any{int64(3), int64(2), int64(1), int64(0)}},
	} {
		for _, items := range [][]any{tc.items, typedTestItems(tc.items)} {
			args := []any{&list{items: items}, pkg.funcs[tc.name]}
			for budget := 1; budget <= 80; budget++ {
				m.steps, m.stepBudgetDelta, m.typedTransformDisabled = 0, budget-DefaultRunSteps, true
				want, werr := attemptTransform(m, at, args, tc.filter, false)
				wsteps := m.steps
				for _, workers := range []int{0, 4} {
					m.steps, m.parallelWorkers, m.typedTransformDisabled = 0, workers, false
					got, err := attemptTransform(m, at, args, tc.filter, workers > 0)
					if !reflect.DeepEqual(werr, err) || !reflect.DeepEqual(want, got) || m.steps != wsteps || args[0].(*list).mapping != 0 {
						t.Fatalf("%s budget=%d workers=%d got=%v/%v/%d want=%v/%v/%d", tc.name, budget, workers, got, err, m.steps, want, werr, wsteps)
					}
				}
			}
		}
	}
}

func TestTypedTransformFallbackAndOracleControl(t *testing.T) {
	m, pkg, at := parallelMachine(t, typedTransformFixture)
	xs := &list{items: typedTestItems([]any{int64(3), int64(2), int64(1)})}
	args := []any{xs, pkg.funcs["Square"]}
	for _, workers := range []int{0, 4} {
		m.steps, m.parallelWorkers, m.typedTransformDisabled, m.typedTransformHits, m.typedTransformFallbacks = 0, workers, true, 0, 0
		if _, e := attemptTransform(m, at, args, false, workers > 0); e != nil || m.typedTransformHits != 0 {
			t.Fatal("oracle control did not disable specialization", e)
		}
		m.steps, m.typedTransformDisabled = 0, false
		xs.items[2] = "bad"
		wantFallbacks := 1
		if workers > 0 {
			wantFallbacks = 0 // Mixed kinds rejected from specialization during scalar validation.
		}
		if _, e := attemptTransform(m, at, args, false, workers > 0); e == nil || m.typedTransformFallbacks != wantFallbacks || m.typedTransformHits != 0 {
			t.Fatal("guard failure did not use expected path", e, m.typedTransformFallbacks)
		}
		xs.items[2] = int64(1)
		m.steps = 0
		if _, e := attemptTransform(m, at, args, false, workers > 0); e != nil || m.typedTransformHits != 1 {
			t.Fatal("did not retry", e)
		}
		m.steps = 0
		if _, e := attemptTransform(m, at, []any{xs, pkg.funcs["Noisy"]}, false, true); e == nil {
			t.Fatal("impure callback allowed")
		}
	}
}

func TestTypedTransformKnownBudgetSkipsWorkers(t *testing.T) {
	m, pkg, at := parallelMachine(t, typedTransformFixture)
	xs := &list{items: []any{int64(1), int64(2), int64(3), int64(4), int64(5), int64(6), int64(7), int64(8)}}
	for _, tc := range []struct {
		name   string
		filter bool
	}{{"Square", false}, {"Even", true}} {
		args := []any{xs, pkg.funcs[tc.name]}
		m.steps, m.stepBudgetDelta, m.parallelWorkers, m.typedTransformDisabled = 0, 0, -1, true
		if _, err := attemptTransform(m, at, args, tc.filter, true); err != nil {
			t.Fatal(err)
		}
		full := m.steps
		for _, limit := range []int{len(xs.items), full - 1, full, full + 1} {
			m.steps, m.stepBudgetDelta, m.parallelWorkers, m.typedTransformDisabled = 0, limit-DefaultRunSteps, -1, true
			want, werr := attemptTransform(m, at, args, tc.filter, true)
			steps := m.steps
			m.steps, m.parallelWorkers, m.typedTransformDisabled, m.parallelRuns, m.parallelReplays, m.parallelDiscardedSteps, m.typedTransformHits, m.typedTransformFallbacks = 0, 4, false, 0, 0, 0, 0, 0
			got, err := attemptTransform(m, at, args, tc.filter, true)
			if !reflect.DeepEqual(want, got) || !reflect.DeepEqual(werr, err) || m.steps != steps || xs.mapping != 0 || m.parallelWorker {
				t.Fatalf("%s budget %d steps=%d/%d errors=%v/%v", tc.name, limit, m.steps, steps, err, werr)
			}
			if limit < full && (m.parallelRuns != 0 || m.parallelReplays != 0 || m.parallelDiscardedSteps != 0 || m.typedTransformHits != 0 || m.typedTransformFallbacks != 0) {
				t.Fatalf("known insufficient budget speculated: runs=%d replays=%d discarded=%d", m.parallelRuns, m.parallelReplays, m.parallelDiscardedSteps)
			}
			if limit >= full && m.typedTransformHits != 1 {
				t.Fatal("sufficient budget failed to specialize")
			}
		}
	}
}

func TestTypedTransformMixedInputsPreflight(t *testing.T) {
	m, pkg, at := parallelMachine(t, typedTransformFixture)
	for _, tail := range []any{float64(1.5), "text", true, nil} {
		items := make([]any, 8192)
		for i := range items {
			items[i] = int64(i)
		}
		items[len(items)-1] = tail
		xs := &list{items: items}
		args := []any{xs, pkg.funcs["Identity"]}
		m.steps, m.parallelWorkers, m.typedTransformDisabled = 0, -1, true
		want, werr := attemptTransform(m, at, args, false, true)
		steps := m.steps
		m.steps, m.parallelWorkers, m.typedTransformDisabled, m.typedTransformHits, m.typedTransformFallbacks, m.parallelReplays = 0, 4, false, 0, 0, 0
		got, err := attemptTransform(m, at, args, false, true)
		if werr != nil || err != nil || !reflect.DeepEqual(want, got) || m.steps != steps || m.typedTransformHits != 0 || m.typedTransformFallbacks != 0 || m.parallelReplays != 0 {
			t.Fatalf("tail=%T err=%v steps=%d/%d typed hits=%d fallbacks=%d replays=%d", tail, err, m.steps, steps, m.typedTransformHits, m.typedTransformFallbacks, m.parallelReplays)
		}
		// A mismatch must not short-circuit scalar validation of later items.
		xs.items[0] = "mixed"
		xs.items[len(items)-1] = &list{}
		m.steps, m.parallelRuns = 0, 0
		if got, err = attemptTransform(m, at, args, false, true); got != nil || err == nil || m.steps != 0 || m.parallelRuns != 0 {
			t.Fatalf("invalid tail escaped preflight: %v steps=%d", err, m.steps)
		}
	}
}

// The minimum is an implementation threshold, never an API restriction.
// Check every length around the boundary, with ordinary and explicit
// parallel requests, and verify exact values and logical charges.
func TestTypedTransformMinimumItems(t *testing.T) {
	m, pkg, at := parallelMachine(t, typedTransformFixture)
	for _, tc := range []struct {
		name   string
		filter bool
	}{{"Square", false}, {"Even", true}, {"Polynomial", false}} {
		for n := 0; n <= 10; n++ {
			xs := &list{items: make([]any, n)}
			for i := range xs.items {
				xs.items[i] = int64(i + 1)
			}
			args := []any{xs, pkg.funcs[tc.name]}
			for _, parallel := range []bool{false, true} {
				m.steps, m.typedTransformDisabled, m.parallelWorkers = 0, true, 0
				want, werr := attemptTransform(m, at, args, tc.filter, parallel)
				steps := m.steps
				m.steps, m.typedTransformDisabled, m.typedTransformHits, m.typedTransformFallbacks, m.parallelRuns = 0, false, 0, 0, 0
				got, err := attemptTransform(m, at, args, tc.filter, parallel)
				wantHits := 0
				if n >= 8 {
					wantHits = 1
				}
				if werr != nil || err != nil || !reflect.DeepEqual(want, got) || steps != m.steps || m.typedTransformHits != wantHits || m.typedTransformFallbacks != 0 || m.parallelRuns != 0 || xs.mapping != 0 {
					t.Fatalf("%s length=%d parallel=%v err=%v/%v steps=%d/%d hits=%d/%d fallback=%d workers=%d", tc.name, n, parallel, err, werr, m.steps, steps, m.typedTransformHits, wantHits, m.typedTransformFallbacks, m.parallelRuns)
				}
				if m.typedTransformEnabled(n) != (n >= 8) {
					t.Fatal("incorrect specialization eligibility")
				}
			}
		}
	}
}

// A fresh script machine uses typed collection kernels without any private
// flag. This does not turn on ordinary typed range/list-loop research.
func TestParallelDefaultActivation(t *testing.T) {
	m, pkg, at := parallelMachine(t, typedTransformFixture)
	items := []any{int64(1), int64(2), int64(3), int64(4), int64(5), int64(6), int64(7), int64(8)}
	for _, name := range []string{"Map", "Filter", "ParallelMap", "ParallelFilter"} {
		if listModule().native[name] == nil {
			t.Fatalf("default list module does not export %s", name)
		}
	}
	for _, parallel := range []bool{false, true} {
		m.steps, m.typedTransformHits = 0, 0
		got, err := attemptTransform(m, at, []any{&list{items: items}, pkg.funcs["Square"]}, false, parallel)
		if err != nil || got == nil || got.items[7] != int64(64) || m.typedTransformHits != 1 || m.steps != 48 || m.typedLoopMode || m.typedLoopHits != 0 {
			t.Fatalf("parallel=%v result=%v err=%v steps=%d hits=%d ordinary loop hits=%d", parallel, got, err, m.steps, m.typedTransformHits, m.typedLoopHits)
		}
	}
}
