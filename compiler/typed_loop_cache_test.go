//go:build nutria_experimental_typed_loop && !nutria_experimental_parallel

package compiler

import (
	"fmt"
	"math"
	"reflect"
	"strings"
	"testing"
)

func TestTypedLoopStructuralRejectionCached(t *testing.T) {
	// The first assignment has a dynamic mismatch on the first call, but
	// the later local declaration makes the loop structurally unsupported.
	m, run := typedLoopRunner(t, `pkg main
fun Work(seed) {
    let total = seed
    for i := 1..3 {
        total += 1
        let y = i
        total += y
    }
    ret total
}`)
	m.typedLoopMode = true
	_, fail := loopCapture(run, "bad")
	if fail == nil {
		t.Fatal("expected interpreter error")
	}
	for i := 0; i < 10; i++ {
		if got := run(int64(0)); got != int64(9) {
			t.Fatalf("fallback value: %v", got)
		}
	}
	if m.typedLoopStructuralChecks != 1 || m.typedLoopLowerings != 0 || m.typedLoopHits != 0 {
		t.Fatalf("structure checks=%d lowerings=%d hits=%d", m.typedLoopStructuralChecks, m.typedLoopLowerings, m.typedLoopHits)
	}
	for _, site := range m.typedLoopPlans {
		if site.eligible {
			t.Fatal("expected permanent rejection")
		}
	}
}

func TestTypedLoopDynamicShapesRetried(t *testing.T) {
	m, run := typedLoopRunner(t, `pkg main
fun Work(n, seed, multiplier) {
    let total = seed
    for i := 1..n {
        total *= multiplier
    }
    ret total
}`)
	args := [][]any{
		{int64(3), "bad", int64(2)},
		{int64(3), int64(2), int64(2)},
		{int64(3), float64(2), float64(0.5)},
		{int64(3), false, int64(2)},
		{int64(3), int64(2), int64(2)},
		{int64(3), float64(2), float64(0.5)},
	}
	hits := 0
	for _, a := range args {
		m.typedLoopMode = false
		want, fail := loopCapture(run, a...)
		billed := m.steps
		m.typedLoopMode = true
		got, err := loopCapture(run, a...)
		if !loopSame(want, got) || !reflect.DeepEqual(fail, err) || m.steps != billed {
			t.Fatalf("parity failed: %v", a)
		}
		if fail == nil {
			hits++
		}
		if m.typedLoopHits != hits {
			t.Fatalf("supported shape failed to specialize: %v", a)
		}
	}
	if m.typedLoopStructuralChecks != 1 || m.typedLoopLowerings != 4 {
		t.Fatalf("checks=%d lowerings=%d; want 1, 4", m.typedLoopStructuralChecks, m.typedLoopLowerings)
	}
}

func TestTypedLoopVariantsBoundedAndReplaceable(t *testing.T) {
	m, run := typedLoopRunner(t, `pkg main
fun Work(a,b,c) {
    for i := 1..3 {
        a += a
        b += b
        c += c
    }
    ret a
}`)
	for pass := 0; pass < 2; pass++ {
		for mask := 0; mask < 8; mask++ {
			args := []any{int64(1), int64(2), int64(3)}
			for i := range args {
				if mask&(1<<i) != 0 {
					args[i] = float64(i + 1)
				}
			}
			m.typedLoopMode = false
			want := run(args...)
			steps := m.steps
			m.typedLoopMode = true
			before := m.typedLoopHits
			if got := run(args...); !loopSame(want, got) || m.steps != steps || m.typedLoopHits != before+1 {
				t.Fatalf("shape %d did not specialize", mask)
			}
			for _, site := range m.typedLoopPlans {
				count := 0
				for _, p := range site.plans {
					if p != nil {
						count++
					}
				}
				if count > loopSiteVariants {
					t.Fatal("cache grew past cap")
				}
			}
		}
	}
}

func TestTypedLoopIterationThreshold(t *testing.T) {
	m, run := typedLoopRunner(t, loopWorkloads[0].source)
	m.typedLoopMode = true
	m.typedLoopBypassThreshold = false
	for _, n := range []int64{1, typedLoopMinIterations - 1, typedLoopMinIterations, typedLoopMinIterations + 1} {
		want := n * (n + 1) * (2*n + 1) / 6
		if got := run(n, int64(0)); got != want {
			t.Fatalf("n=%d: got %v want %d", n, got, want)
		}
		if n < typedLoopMinIterations && (m.typedLoopHits != 0 || len(m.typedLoopPlans) != 0) {
			t.Fatal("short loop did planning work")
		}
	}
	if m.typedLoopHits != 2 || m.typedLoopStructuralChecks != 1 || m.typedLoopLowerings != 1 {
		t.Fatalf("threshold counters: %+v", m.typedLoopState)
	}
	for _, c := range []struct {
		start, end int64
		inclusive  bool
		want       bool
	}{
		{math.MinInt64, math.MaxInt64, true, true},
		{math.MinInt64, math.MaxInt64, false, true},
		{math.MaxInt64, math.MaxInt64, true, false},
		{math.MaxInt64, math.MinInt64, false, false},
		{math.MaxInt64 - int64(typedLoopMinIterations) + 1, math.MaxInt64, true, true},
		{math.MaxInt64 - int64(typedLoopMinIterations) + 1, math.MaxInt64, false, false},
	} {
		if got := rangeHasMinimumIterations(c.start, c.end, c.inclusive, typedLoopMinIterations); got != c.want {
			t.Fatalf("unexpected threshold for %+v", c)
		}
	}
}

func thresholdWorkloads() []loopWorkload {
	workloads := append([]loopWorkload(nil), loopWorkloads...)
	return append(workloads,
		loopWorkload{"CheapIncrement", `pkg main
fun Work(n, seed) {
    let total = seed
    for i := 1..n { total += 1 }
    ret total
}`, []any{int64(20000), int64(0)}},
		loopWorkload{"EmptyLoop", `pkg main
fun Work(n, seed) {
    for i := 1..n {}
    ret seed
}`, []any{int64(20000), int64(0)}},
	)
}

func BenchmarkTypedLoopThreshold(b *testing.B) {
	workloads := thresholdWorkloads()
	for _, w := range workloads {
		for _, n := range []int64{1, 4, 8, 16, 32, 64, 128, 256, 512} {
			for _, mode := range []string{"Interpreter", "Cold", "Warm"} {
				b.Run(fmt.Sprintf("%s/N%d/%s", w.name, n, mode), func(b *testing.B) {
					m, run := typedLoopRunner(b, w.source)
					args := append([]any(nil), w.args...)
					args[0] = n
					want := run(args...)
					steps := m.steps
					m.typedLoopMode = mode != "Interpreter"
					if mode == "Warm" {
						run(args...)
					}
					b.ReportAllocs()
					b.ResetTimer()
					var got any
					for i := 0; i < b.N; i++ {
						if mode == "Cold" {
							m.typedLoopPlans = nil
						}
						got = run(args...)
					}
					b.StopTimer()
					if !loopSame(want, got) || m.steps != steps || m.typedLoopMode && m.typedLoopHits == 0 {
						b.Fatal("parity failed")
					}
					b.ReportMetric(float64(steps), "steps/op")
				})
			}
		}
	}
}

// This paired benchmark measures the real guard path, not the forced
// specialization path used to find the cold/warm break-even point.
func BenchmarkTypedLoopGated(b *testing.B) {
	for _, w := range thresholdWorkloads() {
		for _, n := range []int64{1, 32, 63, 64, 128} {
			for _, mode := range []string{"Interpreter", "GatedCold"} {
				b.Run(fmt.Sprintf("%s/N%d/%s", w.name, n, mode), func(b *testing.B) {
					m, run := typedLoopRunner(b, w.source)
					args := append([]any(nil), w.args...)
					args[0] = n
					want := run(args...)
					steps := m.steps
					m.typedLoopMode = mode == "GatedCold"
					m.typedLoopBypassThreshold = false
					b.ReportAllocs()
					b.ResetTimer()
					var got any
					for i := 0; i < b.N; i++ {
						m.typedLoopPlans = nil
						got = run(args...)
					}
					b.StopTimer()
					if !loopSame(want, got) || m.steps != steps {
						b.Fatal("parity failed")
					}
					if m.typedLoopMode && n < typedLoopMinIterations && (m.typedLoopHits != 0 || m.typedLoopStructuralChecks != 0) {
						b.Fatal("short loop planned")
					}
					if m.typedLoopMode && n >= typedLoopMinIterations && m.typedLoopHits != b.N {
						b.Fatal("eligible loop did not specialize")
					}
				})
			}
		}
	}
}

func TestTypedLoopStructuralLimitCached(t *testing.T) {
	body := strings.Repeat("total += i; ", 300)
	m, run := typedLoopRunner(t, "pkg main\nfun Work() { let total = 0; for i := 1..3 { "+body+" }; ret total }\n")
	m.typedLoopMode = true
	for i := 0; i < 2; i++ {
		if got := run(); got != int64(1800) {
			t.Fatalf("fallback value %v", got)
		}
	}
	if m.typedLoopStructuralChecks != 1 || m.typedLoopLowerings != 0 || m.typedLoopHits != 0 {
		t.Fatal("oversized structural plan was not cached as rejected")
	}
}

func TestTypedLoopTypeSpecificOperatorRetried(t *testing.T) {
	m, run := typedLoopRunner(t, "pkg main\nfun Work(x,y) { for i := 1..3 { x %= y }; ret x }\n")
	m.typedLoopMode = true
	if _, err := loopCapture(run, float64(5), float64(3)); err == nil {
		t.Fatal("Float remainder must fail")
	}
	if got := run(int64(5), int64(3)); got != int64(2) || m.typedLoopHits != 1 {
		t.Fatalf("Int remainder did not specialize: %v", got)
	}
	if m.typedLoopStructuralChecks != 1 || m.typedLoopLowerings != 2 {
		t.Fatal("type-specific operator failure poisoned structurally eligible loop")
	}
}
