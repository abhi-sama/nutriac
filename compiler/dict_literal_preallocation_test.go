package compiler

import (
	"bytes"
	"fmt"
	"io"
	"strings"
	"testing"
)

func TestDictPreallocationKeepsOrderAndSteps(t *testing.T) {
	for _, size := range []int{0, 1, 2, 16, 64, 65} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			fields := make([]string, size)
			for i := range fields {
				fields[i] = fmt.Sprintf("\"k%d\": %d", i, i)
			}
			path := source(t, t.TempDir(), "main.nutria", "pkg main\nfun Work() { ret {"+strings.Join(fields, ", ")+"} }\n")
			var m machine
			pkg, at := m.preparePackage(path, io.Discard, true)
			v := m.call(pkg.funcs["Work"], at, nil).(*ordered)
			if len(v.keys) != size || len(v.items) != size || m.steps != 2+2*size {
				t.Fatalf("size %d: keys=%d items=%d steps=%d", size, len(v.keys), len(v.items), m.steps)
			}
			for i, k := range v.keys {
				if k != fmt.Sprintf("k%d", i) || v.items[k] != int64(i) {
					t.Fatalf("field %d: got key %v and value %v", i, k, v.items[k])
				}
			}
		})
	}
}

func TestDictPreallocationChecksDuplicateBeforeValue(t *testing.T) {
	path := source(t, t.TempDir(), "main.nutria", `pkg main
fun Key(label) { Println(label); ret "same" }
fun Value(label) { Println(label); ret 0 }
fun Main() {
    let _ = {Key("first key"): Value("first value"), Key("duplicate key"): Value("must not execute")}
}
`)
	var out bytes.Buffer
	err := Run(path, &out)
	if err == nil || !strings.Contains(err.Error(), "duplicate dictionary key") || out.String() != "first key\nfirst value\nduplicate key\n" {
		t.Fatalf("output %q, diagnostic %v", out.String(), err)
	}
}
func BenchmarkDictLiteralAllocation(b *testing.B) {
	for _, fields := range []int{1, 4, 8, 16, 64, 80} {
		b.Run(fmt.Sprint(fields), func(b *testing.B) {
			parts := make([]string, fields)
			for i := range parts {
				parts[i] = fmt.Sprintf("\"k%d\": %d", i, i)
			}
			run, m := benchRunnerWithMachine(b, "pkg main\nfun Work() { ret {"+strings.Join(parts, ", ")+"} }\n")
			expected := run().(*ordered)
			if len(expected.keys) != fields {
				b.Fatal("literal cardinality")
			}
			steps := m.steps
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				run()
			}
			b.ReportMetric(float64(steps), "billed-steps/op")
		})
	}
}
