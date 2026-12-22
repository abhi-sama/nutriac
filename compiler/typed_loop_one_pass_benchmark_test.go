//go:build nutria_experimental_typed_loop && !nutria_experimental_parallel

package compiler

import (
	"math"
	"reflect"
	"testing"
)

func BenchmarkOnePassReductionFallback(b *testing.B) {
	for _, kind := range []string{"IntMixedLate", "FloatNonFiniteLate", "IntOverflowLate", "BudgetTooSmall"} {
		b.Run(kind, func(b *testing.B) {
			m, run := typedLoopRunner(b, listWorkProgram)
			xs := &list{items: make([]any, 20000)}
			var seed any = int64(0)
			for i := range xs.items {
				xs.items[i] = int64(1)
				if kind == "FloatNonFiniteLate" {
					xs.items[i] = float64(1)
					seed = float64(0)
				}
			}
			switch kind {
			case "IntMixedLate":
				xs.items[len(xs.items)-1] = "bad"
			case "FloatNonFiniteLate":
				xs.items[len(xs.items)-1] = math.Inf(1)
			case "IntOverflowLate":
				xs.items[len(xs.items)-1] = int64(math.MaxInt64)
			case "BudgetTooSmall":
				m.stepBudgetDelta = 60000 - DefaultRunSteps
			}
			want, fail := loopCapture(run, xs, seed)
			steps := m.steps
			m.typedLoopMode = true
			m.typedLoopBypassThreshold = false
			loopCapture(run, xs, seed)
			hits := m.typedLoopListHits
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				got, err := loopCapture(run, xs, seed)
				if !loopSame(got, want) || !reflect.DeepEqual(err, fail) || steps != m.steps || m.typedLoopListHits != hits {
					b.Fatal("fallback changed")
				}
			}
			b.StopTimer()
			b.ReportMetric(float64(steps), "steps/op")
		})
	}
}
