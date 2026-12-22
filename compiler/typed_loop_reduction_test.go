//go:build nutria_experimental_typed_loop && !nutria_experimental_parallel

package compiler

import (
	"math"
	"reflect"
	"testing"
)

func TestTypedListReductionRecognition(t *testing.T) {
	for _, c := range []struct {
		body string
		sum  bool
	}{
		{"total += value", true},
		{"total = total + value", true},
		{"total = value + total", true},
		{"total += 1", false},
		{"total += value * value", false},
		{"total -= value", false},
		{"total += value; total += value", false},
		{"if value > 0 { total += value }", false},
		{"total = value + value", false},
	} {
		t.Run(c.body, func(t *testing.T) {
			m, run := typedLoopRunner(t, "pkg main\nfun Work(xs) { let total = 0; for value := xs { "+c.body+" }; ret total }")
			xs := &list{items: []any{int64(1), int64(2), int64(3)}}
			want := run(xs)
			steps := m.steps
			m.typedLoopMode = true
			if got := run(xs); !loopSame(got, want) || m.steps != steps || m.typedLoopListHits != 1 {
				t.Fatal("specialized result or budget differs")
			}
			for _, site := range m.typedLoopPlans {
				for _, plan := range site.plans {
					if plan == nil {
						continue
					}
					if _, ok := plan.fast.listSum(uint8(plan.index), plan.iteratorKind); ok != c.sum {
						t.Fatalf("sum recognition=%v, want %v", ok, c.sum)
					}
				}
			}
		})
	}
}

func TestTypedListReductionLateFailures(t *testing.T) {
	for _, c := range []struct {
		name  string
		seed  any
		items []any
	}{
		{"late overflow", int64(0), []any{int64(1), int64(2), int64(math.MaxInt64), int64(-4)}},
		{"late underflow", int64(0), []any{int64(-1), int64(-2), int64(math.MinInt64), int64(4)}},
		{"late float overflow", float64(0), []any{float64(1), math.MaxFloat64, math.MaxFloat64, -math.MaxFloat64}},
		{"rounded sequentially", float64(0), []any{float64(1e16), float64(1), float64(-1e16), math.Copysign(0, -1)}},
		{"negative zero", math.Copysign(0, -1), []any{math.Copysign(0, -1), math.Copysign(0, -1)}},
	} {
		t.Run(c.name, func(t *testing.T) {
			for _, body := range []string{"total += value", "total = value + total"} {
				m, run := typedLoopRunner(t, "pkg main\nfun Work(xs, seed) { let total = seed; for value := xs { "+body+" }; ret total }")
				xs := &list{items: c.items}
				for limit := 0; limit <= 64; limit++ {
					m.stepBudgetDelta = limit - DefaultRunSteps
					m.typedLoopMode = false
					want, fail := loopCapture(run, xs, c.seed)
					steps := m.steps
					m.typedLoopMode = true
					got, err := loopCapture(run, xs, c.seed)
					if !loopSame(got, want) || !reflect.DeepEqual(err, fail) || m.steps != steps || xs.iterating != 0 {
						t.Fatalf("%s budget %d changed result, diagnostic or steps", body, limit)
					}
				}
			}
		})
	}
}

func TestOnePassListSumNoPartialPublication(t *testing.T) {
	for _, c := range []struct {
		name   string
		op     loopFastOp
		seed   uint64
		items  []any
		budget int64
	}{
		{"late mixed", fastIntAdd, 7, []any{int64(1), int64(2), "bad"}, 100},
		{"late overflow", fastIntAdd, 7, []any{int64(1), int64(math.MaxInt64)}, 100},
		{"late Float nonfinite", fastFloatAdd, math.Float64bits(7), []any{float64(1), math.Inf(1)}, 100},
		{"late Float NaN", fastFloatAdd, math.Float64bits(7), []any{float64(1), math.NaN()}, 100},
		{"insufficient budget", fastIntAdd, 7, []any{int64(1), int64(2)}, 7},
	} {
		t.Run(c.name, func(t *testing.T) {
			var regs [loopMaxRegisters]uint64
			regs[0] = c.seed
			if used, ok := executeListSum(&regs, loopFastInstruction{op: c.op, dst: 0, a: 0, b: 1, steps: 4}, c.items, c.budget); ok || used != 0 || regs[0] != c.seed {
				t.Fatal("failed reduction published speculative steps or state")
			}
		})
	}
}
