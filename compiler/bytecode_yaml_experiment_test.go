//go:build nutria_experimental_vm && !js && !wasip1

// Copyright 2026 Naren Yellavula
// SPDX-License-Identifier: Apache-2.0

package compiler

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/nutria-lang/nutriac/token"
)

func TestBytecodeReadParity(t *testing.T) {
	const program = `pkg main
rec Row { name, total }
fun Read(xs, i) { ret xs[i].total }
fun Main() {
    Println("before")
    let rows = [Row { name: "café", total: 7 }, Row { name: "tea", total: 9 }]
    Println(Read(rows, 0))
    Println(Read(rows, 1))
    Println(Read(rows, 2))
}`
	path := source(t, t.TempDir(), "main.nutria", program)
	for n := 1; n <= 60; n++ {
		var a, b bytes.Buffer
		x := RunWithOptions(path, &a, RunOptions{MaxSteps: n, IncludeSource: true})
		y := RunWithOptions(path, &b, RunOptions{MaxSteps: n, IncludeSource: true, ExperimentalBytecode: true})
		if a.String() != b.String() || !reflect.DeepEqual(x, y) {
			t.Fatalf("limit %d: tree=%q %v, vm=%q %v", n, a.String(), x, b.String(), y)
		}
	}
	var m machine
	m.bytecode = newBytecodeState()
	entry := m.prepare(path, io.Discard, true)
	read := entry.pkg.funcs["Read"]
	if p := m.bytecodePlan(read); p == nil {
		t.Fatal("read path did not lower")
	}
	for _, check := range []struct {
		value any
		code  string
	}{
		{&list{items: []any{}}, token.IndexBounds},
		{&list{items: []any{int64(1)}}, ""},
		{&list{items: []any{m.call}}, ""},
	} {
		run := func(vm bool) (err error) {
			if vm {
				m.bytecode = newBytecodeState()
			} else {
				m.bytecode = nil
			}
			m.steps = 0
			defer m.captureDiagnostic(&err)
			m.call(read, read.decl.Name.At, []any{check.value, int64(0)})
			return
		}
		a, b := run(false), run(true)
		if a == nil || !reflect.DeepEqual(a, b) {
			t.Fatalf("unpaired errors for %T: %v / %v", check.value, a, b)
		}
		d := a.(*token.Diagnostic)
		if check.code != "" && d.Code != check.code {
			t.Fatalf("wrong code: %v", d)
		}
	}
}

// NUTRIA_VM_YAML_DIR is a local, pinned nutria-yaml checkout containing the
// original smoke.nutria and benchmark-fixtures/*.yml. Warm parse omits file
// loading and traversal; the regular CLI smoke tests measure the full scan.
func BenchmarkBytecodeYAML(b *testing.B) {
	root := os.Getenv("NUTRIA_VM_YAML_DIR")
	if root == "" {
		b.Skip("set NUTRIA_VM_YAML_DIR to a pinned fixture checkout")
	}
	docs, err := filepath.Glob(filepath.Join(root, "benchmark-fixtures", "*.yml"))
	if err != nil || len(docs) == 0 {
		b.Fatalf("missing pinned YAML inputs: %v", err)
	}
	for _, file := range docs {
		input, err := os.ReadFile(file)
		if err != nil {
			b.Fatal(err)
		}
		b.Run(strings.TrimSuffix(filepath.Base(file), ".yml"), func(b *testing.B) {
			var expectedSteps int
			for _, vm := range []bool{false, true} {
				mode := "Tree"
				if vm {
					mode = "VM"
				}
				b.Run(mode, func(b *testing.B) {
					var m machine
					if vm {
						m.bytecode = newBytecodeState()
						m.bytecode.measureSteps = true
					}
					entry := m.prepare(filepath.Join(root, "smoke.nutria"), io.Discard, true)
					parser := entry.imports["yaml"].funcs["TryParse"]
					args := []any{string(input)}
					check := func(value any) {
						b.Helper()
						v := value.(*recordValue)
						if v.values[v.kind.slots["ok"]] != true {
							b.Fatalf("failed to parse %s: %+v", file, v)
						}
					}
					check(m.call(parser, parser.decl.Name.At, args))
					steps := m.steps
					if !vm {
						expectedSteps = steps
					} else {
						if steps != expectedSteps {
							b.Fatalf("step difference: got %d, want %d", steps, expectedSteps)
						}
						var names []string
						for fn, prog := range m.bytecode.plans {
							if prog != nil {
								names = append(names, fn.decl.Name.Text)
							}
						}
						sort.Strings(names)
						b.Logf("%d compiled invocations; %d/%d reached functions lowered; %.1f%% of billed steps in VM (%s)",
							m.bytecode.executed, len(names), len(m.bytecode.plans), float64(m.bytecode.vmSteps)*100/float64(steps), strings.Join(names, ","))
						m.bytecode.measureSteps = false
					}
					b.ReportAllocs()
					b.ResetTimer()
					var last any
					for i := 0; i < b.N; i++ {
						m.steps = 0
						last = m.call(parser, parser.decl.Name.At, args)
					}
					b.StopTimer()
					check(last)
					if steps != m.steps {
						b.Fatal(fmt.Errorf("billed step change: %d vs %d", steps, m.steps))
					}
					b.ReportMetric(float64(steps), "billed-steps/op")
				})
			}
		})
	}
}
