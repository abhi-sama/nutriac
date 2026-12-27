//go:build !nutria_experimental_typed_loop || nutria_experimental_parallel

package compiler

import (
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

const diamondsFilterProgram = `pkg main
import collections/list
fun Main() {}
fun Tier(x: Int) Int {
    if x >= 10000 { return x*90 }
    if x >= 5000 { return x*95 }
    return x*100
}
fun Tax(x: Int) Int { return (x*10825+50)/100 }
fun Cheap(x: Int) Bool { return x >= 10000 }
fun Branch(x: Int) Bool {
    if x >= 10000 { return true }
    if x >= 5000 { return x%2==0 }
    return false
}
`

func BenchmarkDiamondsFilterFix(b *testing.B) {
	path := os.Getenv("NUTRIA_DIAMONDS")
	if path == "" {
		b.Skip("set NUTRIA_DIAMONDS to the pinned 53,940-price JSON")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		b.Fatal(err)
	}
	if fmt.Sprintf("%x", sha256.Sum256(data)) != "b52c9c8b3d68b12665c08401990b4c2445ca2edd548a180c7eca0e089294f8b3" {
		b.Fatal("projection hash mismatch")
	}
	for _, name := range []string{"Cheap", "Tier", "Tax", "Branch"} {
		slots := []int{0, 4}
		if name == "Cheap" {
			slots = []int{0, 1, 2, 4, 8}
		}
		for _, n := range slots {
			b.Run(fmt.Sprintf("%s/%d", name, n), func(b *testing.B) {
				old := runtime.GOMAXPROCS(max(1, n))
				defer runtime.GOMAXPROCS(old)
				path := filepath.Join(b.TempDir(), "main.nutria")
				if err := os.WriteFile(path, []byte(diamondsFilterProgram), 0600); err != nil {
					b.Fatal(err)
				}
				var m machine
				pkg, at := m.preparePackage(path, io.Discard, false)
				xs := m.decodeJSON(at, data).(*list)
				if xs.length() != 53940 || (xs.rawNumbers() != nil) != numericStorageEnabled {
					b.Fatal("unexpected input representation", xs.length())
				}
				boxed := &list{boxed: xs.boxedView()}
				fn := pkg.funcs[name]
				filter := name == "Cheap" || name == "Branch"
				m.parallelProofs()
				m.stepBudgetDelta = MaxRunSteps - DefaultRunSteps
				m.steps, m.typedTransformDisabled = 0, true
				oracle, e := attemptTransform(&m, at, []any{boxed, fn}, filter, false)
				if e != nil {
					b.Fatal(e)
				}
				steps := m.steps
				if name == "Cheap" && oracle.length() != 5223 {
					b.Fatal(oracle.length())
				}
				m.typedTransformDisabled = false
				args := []any{xs, fn}
				run := func() *list {
					m.steps, m.parallelRuns, m.parallelReplays, m.typedTransformHits, m.typedTransformFallbacks = 0, 0, 0, 0, 0
					y, err := attemptTransform(&m, at, args, filter, n != 0)
					if err != nil || m.steps != steps || m.typedTransformHits != 1 || m.typedTransformFallbacks != 0 || m.parallelReplays != 0 {
						b.Fatalf("executor parity: %v steps %d/%d hits/fallbacks/replays %d/%d/%d", err, m.steps, steps, m.typedTransformHits, m.typedTransformFallbacks, m.parallelReplays)
					}
					if numericStorageEnabled != (y.rawNumbers() != nil) {
						b.Fatal("unexpected output representation")
					}
					return y
				}
				got := run()
				if !sameListResult(got, oracle) {
					b.Fatal("ordered output mismatch")
				}
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					got = run()
				}
				b.StopTimer()
				if !sameListResult(got, oracle) || !sameListResult(xs, boxed) {
					b.Fatal("output/input mismatch")
				}
				b.ReportMetric(float64(steps), "steps/op")
				b.ReportMetric(float64(m.parallelRuns), "parallelruns/op")
				b.ReportMetric(float64(m.typedTransformHits), "typedhits/op")
				b.ReportMetric(float64(m.parallelReplays), "replays/op")
			})
		}
	}
}
