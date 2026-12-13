package compiler

import (
	"github.com/nutria-lang/nutriac/token"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func BenchmarkNutriaRecords(b *testing.B) {
	for _, tc := range []struct {
		name, setup, loop string
		want              any
	}{
		{"Construct2", "", "let p = Point { y: i, x: 3 }; total += p.y", int64(500500)},
		{"ReadField", "let p = Point { x: 3, y: 4 }", "total += p.x", int64(3000)},
		{"CallMethod", "let p = Point { x: 3, y: 4 }", "total += p.Sum()", int64(7000)},
		{"EqualityNested", "let a = Segment { a: Point { x: 3, y: 4 }, b: Point { x: 4, y: 5 } }; let c = Segment { a: Point { x: 3, y: 4 }, b: Point { x: 4, y: 5 } }", "if a == c { total += 1 }", int64(1000)},
		{"EqualityNestedEarlyDifference", "let a = Segment { a: Point { x: 3, y: 4 }, b: Point { x: 4, y: 5 } }; let c = Segment { a: Point { x: 2, y: 4 }, b: Point { x: 4, y: 5 } }", "if a != c { total += 1 }", int64(1000)},
		{"DictConstruct2", "", `let p = {"y": i, "x": 3}; total += p["y"]`, int64(500500)},
		{"DictRead", `let p = {"x": 3, "y": 4}`, `total += p["x"]`, int64(3000)},
		{"FreeFunction", "let p = Point { x: 3, y: 4 }", "total += Sum(p)", int64(7000)},
	} {
		b.Run(tc.name, func(b *testing.B) {
			path := filepath.Join(b.TempDir(), "main.nutria")
			src := `pkg main
rec Point { x: Int, y: Int }
rec Segment { a, b }
Point::Sum(self) { ret self.x + self.y }
fun Sum(p) { ret p.x + p.y }
fun Work() {
    let total = 0
    ` + tc.setup + `
    for i := 1..1000 { ` + tc.loop + ` }
    ret total
}
`
			if err := os.WriteFile(path, []byte(src), 0600); err != nil {
				b.Fatal(err)
			}
			m := machine{}
			pkg, _ := m.preparePackage(path, io.Discard, false)
			fn := pkg.funcs["Work"]
			at := token.Pos{File: path, Line: 1, Column: 1}
			if got := m.call(fn, at, nil); got != tc.want {
				b.Fatalf("got %v, want %v", got, tc.want)
			}
			steps := m.steps
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				m.steps = 0
				m.call(fn, at, nil)
			}
			b.StopTimer()
			b.ReportMetric(float64(steps), "steps/op")
		})
	}
}
