package compiler

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Keep the same call, literal and field reads in each pair. Only the
// parameter, field and return annotations change.
func BenchmarkNominalContracts(b *testing.B) {
	for _, tc := range []struct{ name, decl, annotation, value, loop string }{
		{"Record", "rec Point { x: Int }", ": Point", "Point { x: 3 }", "total += Wrap(p).item.x"},
		{"Enum", "enum Phase { Ready }", ": Phase", "Phase.Ready", "if Wrap(p).item == p { total += 3 }"},
	} {
		for _, annotated := range []bool{false, true} {
			param, result, mode := "", "", "Plain"
			if annotated {
				param, result, mode = tc.annotation, " Box", "Annotated"
			}
			prefix := "pkg main\n" + tc.decl + "\nrec Box { item" + param + " }\n"
			wrap := "fun Wrap(p" + param + ")" + result + " { ret Box { item: p } }\n"
			b.Run("Run/"+tc.name+"/"+mode, func(b *testing.B) {
				run, m := benchRunnerWithMachine(b, prefix+wrap+`fun Work() {
    let p = `+tc.value+`
    let total = 0
    for i := 1..1000 { `+tc.loop+` }
    ret total
}
`)
				if got := run(); got != int64(3000) {
					b.Fatalf("got %v, want 3000", got)
				}
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					run()
				}
				b.StopTimer()
				b.ReportMetric(float64(m.steps), "steps/op")
			})
			b.Run("Check/"+tc.name+"/"+mode, func(b *testing.B) {
				path := filepath.Join(b.TempDir(), "main.nutria")
				var src strings.Builder
				src.WriteString(prefix + wrap + "fun Main() {}\n")
				for i := 0; i < 250; i++ {
					fmt.Fprintf(&src, "fun F%d(p%s)%s { ret Wrap(p) }\n", i, param, result)
				}
				if err := os.WriteFile(path, []byte(src.String()), 0600); err != nil {
					b.Fatal(err)
				}
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					if d := Check(path, nil).Diagnostics; len(d) != 0 {
						b.Fatal(d)
					}
				}
			})
		}
	}
}

// Stress repeated type checks with both enum and record fields, including
// a different order at the call site and in the record declaration.
func BenchmarkMixedNominalContracts(b *testing.B) {
	run, m := benchRunnerWithMachine(b, `pkg main
enum Phase { Ready }
rec Point { x: Int }
rec Route { start: Point, end: Point, via: Point, state: Phase, next: Phase, previous: Phase }
fun RouteFor(a: Point, b: Point, c: Point, x: Phase, y: Phase, z: Phase) Route {
    ret Route { state: x, previous: z, start: a, via: c, end: b, next: y }
}
fun Work() {
    let p = Point { x: 3 }
    let s = Phase.Ready
    let total = 0
    for i := 1..1000 { total += RouteFor(p, p, p, s, s, s).start.x }
    ret total
}
`)
	if got := run(); got != int64(3000) {
		b.Fatalf("got %v, want 3000", got)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		run()
	}
	b.StopTimer()
	b.ReportMetric(float64(m.steps), "steps/op")
}
