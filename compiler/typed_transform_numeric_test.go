//go:build nutria_experimental_numeric_storage && (!nutria_experimental_typed_loop || nutria_experimental_parallel)

package compiler

import (
	"reflect"
	"testing"
)

func TestCompactTransformChainingAndReplay(t *testing.T) {
	m, pkg, at := parallelMachine(t, typedTransformFixture)
	bits := make([]uint64, 4096)
	for i := range bits {
		bits[i] = uint64(i + 300)
	}
	for _, workers := range []int{0, 1, 2, 4, 8} {
		for _, name := range []string{"Square", "Even", "Divide"} {
			// Divide by zero after an earlier successful prefix.
			raw := newNumericList(loopInt, append([]uint64(nil), bits...))
			if name == "Divide" {
				raw.replace(3000, int64(0))
			}
			boxed := &list{boxed: raw.boxedView()}
			m.steps, m.typedTransformDisabled = 0, true
			want, werr := attemptTransform(m, at, []any{boxed, pkg.funcs[name]}, name == "Even", false)
			steps := m.steps
			m.steps, m.typedTransformDisabled, m.parallelWorkers = 0, false, workers
			got, gerr := attemptTransform(m, at, []any{raw, pkg.funcs[name]}, name == "Even", workers > 0)
			if !reflect.DeepEqual(werr, gerr) || !sameListResult(want, got) || m.steps != steps || raw.mappingActive() {
				t.Fatalf("%s/%d: output/error/steps mismatch", name, workers)
			}
			if gerr == nil {
				if got.rawNumbers() == nil {
					t.Fatal("expected compact result")
				}
				// Output ownership is independent of the source.
				got.replace(0, int64(-1))
				if raw.item(0) != int64(300) {
					t.Fatal("result aliases source")
				}
			}
		}
	}
}
