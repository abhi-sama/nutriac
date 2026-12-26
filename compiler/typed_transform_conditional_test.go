//go:build !nutria_experimental_typed_loop || nutria_experimental_parallel

// Copyright 2026 Naren Yellavula
// SPDX-License-Identifier: Apache-2.0

package compiler

import (
	"math"
	"reflect"
	"runtime"
	"testing"
)

const conditionalFixture = parallelFixture + `
fun Tier(x: Int) Int {
   if x >= 10000 { return x*10 }
   if x >= 5000 { return x*5 }
   return 0
}
fun Predicate(x: Int) Bool {
   if x >= 10000 { return true } else { if x >= 5000 { return x%2==0 } else { return false } }
}
fun FloatTier(x: Float) Float {
   if x>=0.0 { return x*0.5 }
   return x
}
fun Fault(x: Int) Int {
   if x==0 { return 100/x }
   if x<0 { return x*9223372036854775807 }
   return x+1
}
fun BadPredicate(x: Int) Bool {
   if x == 0 { return 5/x>0 }
   return x>0
}
fun StartsWithBinding(x: Int) Int { let y = x+1; if y>0 { return y }; return x }
fun Mixed(x) { if x>0 { return 1 }; return true }
fun Incomplete(x) { if x>0 { return 1 } }
fun Called(x) { if x>0 { return Square(x) }; return x }
fun Changed(x) { if x>0 { x+=1 }; return x }
fun NoisyBranch(x) { if x>0 { return x }; Println(x); return x }
`

func conditionalTestItems(items []any) []any {
	out := make([]any, conditionalTransformMinItems)
	for i := range out {
		out[i] = items[i%len(items)]
	}
	return out
}

func TestTypedConditionalTransformCrossover(t *testing.T) {
	m, pkg, at := parallelMachine(t, conditionalFixture)
	for _, n := range []int{0, 7, 8, 16, 32, 63, 64, 65, 128} {
		items := make([]any, n)
		for i := range items {
			items[i] = int64(5000 + i)
		}
		for _, tc := range []struct {
			name    string
			filter  bool
			minimum int
		}{
			{"Tier", false, 64}, {"Predicate", true, 64},
			{"Square", false, 8}, {"Even", true, 8},
		} {
			for _, workers := range []int{0, 4} {
				xs := &list{items: items}
				args := []any{xs, pkg.funcs[tc.name]}
				m.steps, m.typedTransformDisabled, m.parallelWorkers = 0, true, -1
				want, werr := attemptTransform(m, at, args, tc.filter, false)
				steps := m.steps
				m.steps, m.typedTransformDisabled, m.parallelWorkers, m.typedTransformHits = 0, false, workers, 0
				got, err := attemptTransform(m, at, args, tc.filter, workers != 0)
				hit := m.typedTransformHits == 1
				if err != nil || werr != nil || !reflect.DeepEqual(want, got) || m.steps != steps || hit != (n >= tc.minimum) || xs.mapping != 0 {
					t.Fatalf("%s n=%d workers=%d hits=%d steps=%d/%d errors=%v/%v", tc.name, n, workers, m.typedTransformHits, m.steps, steps, err, werr)
				}
			}
		}
	}
}

func TestTypedConditionalTransformParity(t *testing.T) {
	m, pkg, at := parallelMachine(t, conditionalFixture)
	values := conditionalTestItems([]any{int64(326), int64(4999), int64(5000), int64(5001), int64(9999), int64(10000), int64(18823), int64(0)})
	for _, tc := range []struct {
		name   string
		filter bool
		items  []any
	}{
		{"Tier", false, values}, {"Predicate", true, values}, {"Predicate", false, values},
		{"FloatTier", false, conditionalTestItems([]any{0.0, math.Copysign(0, -1), -2.0, 0.25, 20.0})},
	} {
		t.Run(tc.name, func(t *testing.T) {
			xs := &list{items: append([]any(nil), tc.items...)}
			args := []any{xs, pkg.funcs[tc.name]}
			p := lowerTypedTransform(pkg.funcs[tc.name], xs.items[0], tc.filter, true)
			if p == nil || p.minSteps >= p.maxSteps {
				t.Fatalf("missing variable-path typed plan: %+v", p)
			}
			m.steps, m.typedTransformDisabled = 0, true
			want, err := attemptTransform(m, at, args, tc.filter, false)
			if err != nil {
				t.Fatal(err)
			}
			steps := m.steps
			for _, workers := range []int{0, -1, 1, 2, 4, 8} {
				m.steps, m.parallelWorkers, m.typedTransformDisabled, m.typedTransformHits, m.typedTransformFallbacks, m.parallelRuns = 0, workers, false, 0, 0, 0
				got, err := attemptTransform(m, at, args, tc.filter, workers != 0)
				if err != nil || !reflect.DeepEqual(want, got) || m.steps != steps || m.typedTransformHits != 1 || m.typedTransformFallbacks != 0 || xs.mapping != 0 || m.parallelWorkerActive() {
					t.Fatalf("workers=%d want=%v got=%v steps=%d/%d hits=%d err=%v", workers, want, got, steps, m.steps, m.typedTransformHits, err)
				}
				if (runtime.GOOS == "js" || runtime.GOOS == "wasip1") && m.parallelRuns != 0 {
					t.Fatal("WASM started a conditional worker")
				}
				for i, v := range want.items {
					if f, ok := v.(float64); ok && math.Float64bits(f) != math.Float64bits(got.items[i].(float64)) {
						t.Fatal("float bits changed")
					}
				}
				if len(got.items) > 0 {
					got.items[0] = nil
				}
				if !reflect.DeepEqual(xs.items, tc.items) {
					t.Fatal("source mutated or aliased")
				}
			}
		})
	}
}

func TestTypedConditionalTransformExactBudgetAndFailure(t *testing.T) {
	m, pkg, at := parallelMachine(t, conditionalFixture)
	values := []any{int64(326), int64(4999), int64(5000), int64(10000), int64(0), int64(18823), int64(1), int64(5001)}
	for _, tc := range []struct {
		name   string
		filter bool
		items  []any
	}{
		{"Tier", false, values}, {"Predicate", true, values},
		{"Fault", false, []any{int64(1), int64(2), int64(0), int64(-2), int64(2), int64(3), int64(5), int64(7)}},
		{"BadPredicate", true, values},
		{"Tier", false, []any{int64(5000), int64(5001), float64(10000), int64(5000), int64(0), int64(42), int64(2), int64(1)}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			xs := &list{items: conditionalTestItems(tc.items)}
			args := []any{xs, pkg.funcs[tc.name]}
			for limit := 1; limit <= 1200; limit++ {
				m.steps, m.stepBudgetDelta, m.typedTransformDisabled, m.parallelWorkers = 0, limit-DefaultRunSteps, true, -1
				want, werr := attemptTransform(m, at, args, tc.filter, false)
				steps := m.steps
				for _, workers := range []int{0, 4} {
					m.steps, m.typedTransformDisabled, m.parallelWorkers = 0, false, workers
					got, err := attemptTransform(m, at, args, tc.filter, workers > 0)
					if !reflect.DeepEqual(want, got) || !reflect.DeepEqual(werr, err) || m.steps != steps || xs.mapping != 0 || m.parallelWorkerActive() {
						t.Fatalf("limit=%d workers=%d result=%v/%v err=%v/%v steps=%d/%d", limit, workers, got, want, err, werr, m.steps, steps)
					}
				}
			}
		})
	}
}

func TestTypedConditionalRejectsUnsupportedPaths(t *testing.T) {
	_, pkg, _ := parallelMachine(t, conditionalFixture)
	for _, name := range []string{"StartsWithBinding", "Mixed", "Incomplete", "Called", "Changed", "NoisyBranch"} {
		if p := lowerTypedTransform(pkg.funcs[name], int64(7), false, true); p != nil {
			t.Fatalf("%s unexpectedly typed", name)
		}
	}
}

func TestTypedConditionalParallelRejectsEffectfulBranch(t *testing.T) {
	m, pkg, at := parallelMachine(t, conditionalFixture)
	items := conditionalTestItems([]any{int64(1)})
	// The effectful branch cannot happen for these inputs, but the
	// parallel API requires a proof across all paths, not observed inputs.
	xs := &list{items: items}
	got, err := attemptTransform(m, at, []any{xs, pkg.funcs["NoisyBranch"]}, false, true)
	if got != nil || err == nil || m.typedTransformHits != 0 || xs.mapping != 0 {
		t.Fatalf("effectful branch accepted: result=%v err=%v hits=%d", got, err, m.typedTransformHits)
	}
}

func TestTypedConditionalLocalBindingFallback(t *testing.T) {
	m, pkg, at := parallelMachine(t, conditionalFixture)
	args := []any{&list{items: conditionalTestItems([]any{int64(-2), int64(0), int64(7)})}, pkg.funcs["StartsWithBinding"]}
	m.typedTransformDisabled = true
	want, werr := attemptTransform(m, at, args, false, false)
	steps := m.steps
	for _, workers := range []int{0, 4} {
		m.steps, m.typedTransformDisabled, m.parallelWorkers, m.typedTransformHits = 0, false, workers, 0
		got, err := attemptTransform(m, at, args, false, workers != 0)
		if werr != nil || err != nil || !reflect.DeepEqual(want, got) || m.steps != steps || m.typedTransformHits != 0 {
			t.Fatalf("workers=%d result=%v/%v errors=%v/%v steps=%d/%d hits=%d", workers, got, want, err, werr, m.steps, steps, m.typedTransformHits)
		}
	}
}
