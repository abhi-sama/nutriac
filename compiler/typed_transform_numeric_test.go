//go:build nutria_experimental_numeric_storage && (!nutria_experimental_typed_loop || nutria_experimental_parallel)

package compiler

import (
	"math"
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

func TestCompactComparisonFilter(t *testing.T) {
	// Uneven chunks, signed limits and both zero encodings exercise the
	// comparison and the ordered copy of the original values.
	ints := []uint64{1 << 63, ^uint64(0), 0, 1, 2, math.MaxInt64}
	floats := []uint64{math.Float64bits(-1.5), 1 << 63, 0, 1, math.Float64bits(1.5), math.Float64bits(-math.MaxFloat64), math.Float64bits(math.MaxFloat64), math.Float64bits(-math.SmallestNonzeroFloat64)}
	for _, tc := range []struct {
		typ, zero, limit string
		kind             loopType
		values           []uint64
	}{
		{"Int", "0", "1", loopInt, ints},
		{"Float", "0.0", "1.5", loopFloat, floats},
	} {
		bits := make([]uint64, 131)
		for i := range bits {
			bits[i] = tc.values[i%len(tc.values)]
		}
		raw := newNumericList(tc.kind, bits)
		boxed := &list{boxed: raw.boxedView()}
		for _, expr := range []string{
			"x == " + tc.zero, "x != " + tc.zero, "x < " + tc.limit,
			tc.limit + " <= x", tc.limit + " > x", "x >= " + tc.limit,
			"x == x", "x < x", tc.zero + " < " + tc.limit, tc.limit + " < " + tc.zero,
		} {
			t.Run(tc.typ+"/"+expr, func(t *testing.T) {
				m, pkg, at := parallelMachine(t, parallelFixture+"\nfun Keep(x: "+tc.typ+") Bool { return "+expr+" }\n")
				fn := pkg.funcs["Keep"]
				m.steps, m.typedTransformDisabled = 0, true
				_, err := attemptTransform(m, at, []any{boxed, fn}, true, false)
				if err != nil {
					t.Fatal(err)
				}
				full := m.steps
				for _, budget := range []int{full - 1, full, full + 1} {
					m.steps, m.typedTransformDisabled, m.stepBudgetDelta = 0, true, budget-DefaultRunSteps
					want, werr := attemptTransform(m, at, []any{boxed, fn}, true, false)
					wantSteps := m.steps
					for _, workers := range []int{0, 1, 2, 4, 8} {
						m.steps, m.parallelWorkers, m.typedTransformDisabled, m.typedTransformHits = 0, workers, false, 0
						m.parallelReplays = 0
						got, gerr := attemptTransform(m, at, []any{raw, fn}, true, workers != 0)
						if !reflect.DeepEqual(gerr, werr) || m.steps != wantSteps || !sameListResult(got, want) || !sameListResult(raw, boxed) || raw.mappingActive() {
							t.Fatalf("budget=%d workers=%d steps=%d/%d err=%v/%v", budget, workers, m.steps, wantSteps, gerr, werr)
						}
						if gerr != nil {
							if m.typedTransformHits != 0 {
								t.Fatal("insufficient budget must not publish typed output")
							}
							continue
						}
						if m.typedTransformHits != 1 || m.parallelReplays != 0 {
							t.Fatalf("hits=%d replays=%d", m.typedTransformHits, m.parallelReplays)
						}
						if got.capacity() != got.length() {
							t.Fatal("Filter retained excess storage")
						}
						if got.length() > 0 {
							if got.rawNumbers() == nil {
								t.Fatal("lost compact backing")
							}
							replacement := any(int64(123456789))
							if tc.kind == loopFloat {
								replacement = float64(12345.25)
							}
							got.replace(0, replacement)
							if !sameListResult(raw, boxed) {
								t.Fatal("result aliases source")
							}
						}
					}
				}
			})
		}
	}
}

func BenchmarkCompactComparisonFilter(b *testing.B) {
	_, m := benchRunnerWithMachine(b, `pkg main
fun Main() {}
fun Work() {}
fun Keep(x: Int) Bool { return x >= 900 }
`)
	var fn *function
	for _, pkg := range m.loaded {
		if fn = pkg.funcs["Keep"]; fn != nil {
			break
		}
	}
	if fn == nil {
		b.Fatal("missing predicate")
	}
	bits := make([]uint64, 50000)
	for i := range bits {
		bits[i] = uint64(i % 1000)
	}
	args := []any{newNumericList(loopInt, bits), fn}
	filter := transformList(true, false)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		m.steps = 0
		if got := filter(m, fn.decl.Name.At, args).(*list); got.length() != 5000 {
			b.Fatal(got.length())
		}
	}
}
