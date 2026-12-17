package compiler

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nutria-lang/nutriac/token"
)

func BenchmarkNutriaRecordUpdate(b *testing.B) {
	for _, width := range []int{2, 8, 32} {
		decl, setup, explicit := []string{}, []string{}, []string{}
		for i := 0; i < width; i++ {
			field := fmt.Sprintf("f%d", i)
			decl = append(decl, field+": Int")
			setup = append(setup, fmt.Sprintf("%s: %d", field, i))
			if i == 0 {
				explicit = append(explicit, field+": i")
			} else {
				explicit = append(explicit, field+": base."+field)
			}
		}
		for _, tc := range []struct{ name, fields string }{
			{"Explicit", strings.Join(explicit, ", ")},
			{"Spread", "...base, f0: i"},
		} {
			b.Run(fmt.Sprintf("Fields%d/%s", width, tc.name), func(b *testing.B) {
				last := fmt.Sprintf("f%d", width-1)
				src := "pkg main\nrec State { " + strings.Join(decl, ", ") + " }\n" +
					"fun Work() {\n" +
					"    let base = State { " + strings.Join(setup, ", ") + " }\n" +
					"    let sum = 0\n" +
					"    for i := 1..1000 { let next = State { " + tc.fields + " }; sum += next.f0 + next." + last + " }\n" +
					"    ret sum\n}\n"
				path := filepath.Join(b.TempDir(), "main.nutria")
				if err := os.WriteFile(path, []byte(src), 0600); err != nil {
					b.Fatal(err)
				}
				m := machine{}
				pkg, _ := m.preparePackage(path, io.Discard, false)
				fn := pkg.funcs["Work"]
				at := token.Pos{File: path, Line: 1, Column: 1}
				want := int64(500500 + 1000*(width-1))
				if got := m.call(fn, at, nil); got != want {
					b.Fatalf("got %v, want %v", got, want)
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
}
