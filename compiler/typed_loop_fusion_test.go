//go:build nutria_experimental_typed_loop && !nutria_experimental_parallel

package compiler

import (
	"math"
	"reflect"
	"testing"
	"time"
)

// Validate the accounting/dispatch transform directly, in addition to the
// existing interpreter-vs-optimized-path tests.
func TestTypedLoopFusionOperations(t *testing.T) {
	for _, c := range []struct {
		name, body string
		x, y       any
	}{
		{"integer arithmetic", "x = (x + y) * 2 - y; x /= y; x %= 17", int64(5), int64(2)},
		{"float arithmetic", "x = (x + y) * 2.0 - y; x /= y", float64(0.75), float64(1.25)},
		{"integer branches", "if x == y { x += 1 } else { if x != y { x -= 1 } }; if x < y { x += 1 }; if x <= y { x += 1 }; if x > y { x -= 1 }; if x >= y { x -= 1 }", int64(3), int64(2)},
		{"float branches", "if x == y { x += 0.5 } else { if x != y { x -= 0.5 } }; if x < y { x += 0.5 }; if x <= y { x += 0.5 }; if x > y { x -= 0.5 }; if x >= y { x -= 0.5 }", float64(3), float64(2)},
		{"boolean assignment", "x = x == y; if x { x = false } else { x = true }", true, false},
		{"integer equality with store", "if x == y { x = y }; if x != y { x = y }", int64(3), int64(2)},
		{"overflow before budget", "x += y; x += 1", int64(math.MaxInt64), int64(1)},
		{"multiply overflow", "x *= y; x += 1", int64(math.MinInt64), int64(-1)},
		{"division overflow", "x /= y; x += 1", int64(math.MinInt64), int64(-1)},
		{"division by zero", "x /= y; x += 1", int64(4), int64(0)},
		{"remainder min", "x %= y", int64(math.MinInt64), int64(-1)},
		{"float overflow", "x *= y; x += 1.0", math.MaxFloat64, float64(2)},
		{"float division by zero", "x /= y; x += 1.0", float64(4), float64(0)},
	} {
		t.Run(c.name, func(t *testing.T) {
			m, run := typedLoopRunner(t, "pkg main\nfun Work(x, y) { for i := 1..4 { "+c.body+" }; ret x }\n")
			// Test the entire dynamic boundary range, not only successful runs.
			_, baselineError := loopCapture(run, c.x, c.y)
			maxBudget := m.steps + 1
			for limit := 0; limit <= maxBudget; limit++ {
				m.steps = 0
				m.stepBudgetDelta = limit - DefaultRunSteps
				m.typedLoopMode = false
				v, e := loopCapture(run, c.x, c.y)
				steps := m.steps
				for _, unfused := range []bool{true, false} {
					m.typedLoopMode = true
					m.typedLoopUnfused = unfused
					hits := m.typedLoopHits
					got, fail := loopCapture(run, c.x, c.y)
					if !loopSame(got, v) || !reflect.DeepEqual(fail, e) || m.steps != steps {
						t.Fatalf("limit=%d unfused=%v: %v/%v/%d != %v/%v/%d", limit, unfused, got, fail, m.steps, v, e, steps)
					}
					if limit == maxBudget && baselineError == nil && m.typedLoopHits != hits+1 {
						t.Fatal("expected successful specialization, not replay")
					}
				}
			}
			if len(m.typedLoopPlans) != 1 {
				t.Fatal("expected eligible loop plan")
			}
		})
	}
}

func TestTypedLoopFusionShape(t *testing.T) {
	for _, w := range loopWorkloads {
		t.Run(w.name, func(t *testing.T) {
			m, run := typedLoopRunner(t, w.source)
			m.typedLoopMode = true
			run(w.args...)
			for _, site := range m.typedLoopPlans {
				p := site.plans[0]
				before, after := len(p.code), len(p.fast.code)
				t.Logf("instructions per loop body (all branches): %d -> %d, constants hoisted=%d", before, after, len(p.fast.constants))
				if after >= before {
					t.Fatal("expected dispatch reduction")
				}
				copyCount, compareBranch := 0, 0
				for _, op := range p.fast.code {
					if op.op == fastCopy {
						copyCount++
					}
					if op.op == fastCompareBranch {
						compareBranch++
					}
				}
				if copyCount != 0 {
					t.Fatal("expected arithmetic/copy fusion")
				}
				if w.name == "BranchArithmetic" && compareBranch == 0 {
					t.Fatal("expected comparison/branch fusion")
				}
			}
			if m.typedLoopHits != 1 {
				t.Fatal("expected specialization")
			}
		})
	}
}

func BenchmarkTypedLoopFusion(b *testing.B) {
	for _, w := range loopWorkloads {
		for _, n := range []int64{32, 20000} {
			// Fixed fixtures, changing only input count.
			label := "Small"
			if n == 20000 {
				label = "Large"
			}
			for _, mode := range []string{"Unfused", "Fused"} {
				b.Run(w.name+"/"+label+"/"+mode, func(b *testing.B) {
					m, run := typedLoopRunner(b, w.source)
					args := append([]any(nil), w.args...)
					args[0] = n
					want := run(args...)
					steps := m.steps
					m.typedLoopMode = true
					m.typedLoopUnfused = mode == "Unfused"
					start := time.Now()
					got := run(args...)
					cold := time.Since(start)
					if !loopSame(got, want) || m.steps != steps || m.typedLoopHits != 1 {
						b.Fatal("parity failed")
					}
					b.ReportAllocs()
					b.ResetTimer()
					for i := 0; i < b.N; i++ {
						got = run(args...)
					}
					b.StopTimer()
					if !loopSame(got, want) || m.steps != steps {
						b.Fatal("benchmark parity failed")
					}
					b.ReportMetric(float64(steps), "steps/op")
					b.ReportMetric(float64(cold.Nanoseconds()), "first-plan-ns")
				})
			}
		}
	}
}
