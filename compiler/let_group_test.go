package compiler

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nutria-lang/nutriac/token"
)

func TestGroupedLetUsesOrdinaryScopeAndEvaluationOrder(t *testing.T) {
	entry := source(t, t.TempDir(), "main.nutria", `pkg main
fun Mark(n) { Println(n); ret n }
fun Main() {
    let (
        first = Mark(3)
        second = Mark(first + 4)
        _ = Mark(second + 5)
    )
    let (left, _) = (first, second)
    if true {
        let (
            inner = Mark(13)
            total = inner + second
        )
        Println(total)
    }
    Println(left, first, second)
}
`)
	if d := Check(entry, nil).Diagnostics; len(d) != 0 {
		t.Fatalf("check: %v", d)
	}
	var out bytes.Buffer
	if err := Run(entry, &out); err != nil || out.String() != "3\n7\n12\n13\n20\n3 3 7\n" {
		t.Fatalf("output %q, error %v", &out, err)
	}
}

func TestGroupedLetUsesOrdinaryCheckerDiagnostics(t *testing.T) {
	for _, tc := range []struct {
		body, want string
		line       int
	}{
		{"first = 1\n        first = 2", "would shadow a visible local", 5},
		{"first = second\n        second = 2", "undefined name", 4},
	} {
		entry := source(t, t.TempDir(), "main.nutria", "pkg main\nfun Main() {\n    let (\n        "+tc.body+"\n    )\n}\n")
		ds := Check(entry, nil).Diagnostics
		if len(ds) != 1 || ds[0].At.Line != tc.line || !strings.Contains(ds[0].Message, tc.want) {
			t.Fatalf("check: %v, want %q at line %d", ds, tc.want, tc.line)
		}
	}
}

const letGroupOpen = `pkg main
fun Work() {
    let sum = 0
    for i := 1..1000 {
`
const letGroupClose = `
        sum += d + e
    }
    ret sum
}
`

var letGroupForms = []struct{ name, body string }{
	{"Standalone", `
        let a = i
        let b = a + 1
        let c = b + 1
        let d = c + 1
        let e = d + 1`},
	{"Grouped", `
        let (
            a = i
            b = a + 1
            c = b + 1
            d = c + 1
            e = d + 1
        )`},
}

func TestGroupedLetKeepsStepCount(t *testing.T) {
	var baseline int
	for _, form := range letGroupForms {
		entry := source(t, t.TempDir(), "main.nutria", letGroupOpen+form.body+letGroupClose)
		m := machine{}
		pkg, _ := m.preparePackage(entry, io.Discard, false)
		at := token.Pos{File: entry, Line: 1, Column: 1}
		if got := m.call(pkg.funcs["Work"], at, nil); got != int64(1008000) {
			t.Fatalf("%s: got %v", form.name, got)
		}
		if baseline != 0 && m.steps != baseline {
			t.Fatalf("%s: %d steps, standalone %d", form.name, m.steps, baseline)
		}
		baseline = m.steps
	}
}

func BenchmarkGroupedLet(b *testing.B) {
	for _, form := range letGroupForms {
		program := letGroupOpen + form.body + letGroupClose
		b.Run("Parse/"+form.name, func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				if _, err := Parse("bench.nutria", program); err != nil {
					b.Fatal(err)
				}
			}
		})
		b.Run("Execute/"+form.name, func(b *testing.B) {
			entry := filepath.Join(b.TempDir(), "main.nutria")
			if err := os.WriteFile(entry, []byte(program), 0600); err != nil {
				b.Fatal(err)
			}
			m := machine{}
			pkg, _ := m.preparePackage(entry, io.Discard, false)
			fn := pkg.funcs["Work"]
			at := token.Pos{File: entry, Line: 1, Column: 1}
			if got := m.call(fn, at, nil); got != int64(1008000) {
				b.Fatalf("got %v", got)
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
