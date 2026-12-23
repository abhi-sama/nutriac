//go:build !nutria_experimental_typed_loop || nutria_experimental_parallel

package compiler

import (
	"reflect"
	"testing"
)

const filterMemoryFixture = parallelFixture + `
fun Positive(x: Int) Bool { return x > 0 }
fun DividePredicate(x: Int) Bool { return 100 / x > 0 }
`

func TestFilterExactBacking(t *testing.T) {
	m, pkg, at := parallelMachine(t, filterMemoryFixture)
	for _, pct := range []int{0, 1, 50, 100} {
		items := make([]any, 2051)
		want := make([]any, 0)
		for i := range items {
			x := int64(i + 1)
			if i%100 >= pct {
				x = -x
			} else {
				want = append(want, x)
			}
			items[i] = x
		}
		for _, workers := range []int{0, 1, 2, 4, 8} {
			for _, typed := range []bool{false, true} {
				m.steps, m.parallelWorkers, m.typedTransformDisabled = 0, workers, !typed
				xs := &list{items: append([]any(nil), items...)}
				got, err := attemptTransform(m, at, []any{xs, pkg.funcs["Positive"]}, true, workers > 0)
				if err != nil || got == nil {
					t.Fatalf("selectivity=%d workers=%d typed=%v: %v", pct, workers, typed, err)
				}
				if !reflect.DeepEqual(got.items, want) || cap(got.items) != len(want) || m.steps != 6*len(items) {
					t.Fatalf("selectivity=%d workers=%d typed=%v len=%d cap=%d steps=%d err=%v", pct, workers, typed, len(got.items), cap(got.items), m.steps, err)
				}
				if len(got.items) > 0 {
					got.items[0] = int64(0)
				}
				if !reflect.DeepEqual(xs.items, items) || xs.mapping != 0 {
					t.Fatal("result aliases input or mapping guard not restored")
				}
			}
		}
	}
}

func TestFilterFailureReplayAcrossChunks(t *testing.T) {
	m, pkg, at := parallelMachine(t, filterMemoryFixture)
	items := make([]any, 2051)
	for i := range items {
		items[i] = int64(i + 1)
	}
	items[700] = int64(0)
	items[1700] = int64(0)
	xs := &list{items: items}
	args := []any{xs, pkg.funcs["DividePredicate"]}
	want, werr := attemptTransform(m, at, args, true, false)
	steps := m.steps
	if werr == nil || want != nil {
		t.Fatal("expected failure")
	}
	for _, typed := range []bool{false, true} {
		m.steps, m.parallelWorkers, m.typedTransformDisabled = 0, 4, !typed
		got, err := attemptTransform(m, at, args, true, true)
		if !reflect.DeepEqual(werr, err) || got != nil || m.steps != steps || xs.mapping != 0 {
			t.Fatalf("typed=%v steps=%d/%d err=%v/%v", typed, m.steps, steps, err, werr)
		}
	}
}
