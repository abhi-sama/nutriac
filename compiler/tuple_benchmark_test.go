package compiler

import (
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/nutria-lang/nutriac/token"
)

// Every operation runs 1,000 pairs. Parsing and setup of the interpreter are
// excluded. Each pair's two values contribute to the same checked checksum.
func BenchmarkNutriaTuples(b *testing.B) {
	for _, tc := range []struct {
		name, literal, unpack, direct string
	}{
		{"Tuple", "(i, 3)", "let (x, y) = p", ""},
		{"Record", "Pair { x: i, y: 3 }", "let x = p.x; let y = p.y", "total += p.x + p.y"},
		{"List", "[i, 3]", "let x = p[0]; let y = p[1]", "total += p[0] + p[1]"},
	} {
		for _, mode := range []string{"ConstructAndBind", "BindExisting", "ReadDirect"} {
			if mode == "ReadDirect" && tc.direct == "" {
				continue
			}
			b.Run(mode+"/"+tc.name, func(b *testing.B) {
				setup, loop := "let i = 1; let p = "+tc.literal, tc.unpack+"; total += x + y"
				iterator := "_"
				want := int64(4000)
				switch mode {
				case "ConstructAndBind":
					setup, loop, iterator = "", "let p = "+tc.literal+"; "+loop, "i"
					want = 503500
				case "ReadDirect":
					loop = tc.direct
				}
				path := filepath.Join(b.TempDir(), "main.nutria")
				src := "pkg main\nrec Pair { x, y }\nfun Work() {\n let total = 0\n " +
					setup + "\n for " + iterator + " := 1..1000 { " + loop + " }\n ret total\n}\n"
				if err := os.WriteFile(path, []byte(src), 0600); err != nil {
					b.Fatal(err)
				}
				m := machine{}
				pkg, _ := m.preparePackage(path, io.Discard, false)
				fn := pkg.funcs["Work"]
				at := token.Pos{File: path, Line: 1, Column: 1}
				if got := m.call(fn, at, nil); got != want {
					b.Fatalf("got %v, want %v", got, want)
				}
				steps := m.steps
				b.ReportAllocs()
				b.ResetTimer()
				for k := 0; k < b.N; k++ {
					m.steps = 0
					m.call(fn, at, nil)
				}
				b.StopTimer()
				b.ReportMetric(float64(steps), "steps/op")
			})
		}
	}
}
