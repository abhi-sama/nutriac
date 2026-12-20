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
	"strings"
	"testing"
)

const vmBudgetProgram = `pkg main
fun Double(n: Int) Int { ret n * 2 }
fun Main() {
    let total = 0
    for i := 5..-2 {
        if i == 4 { continue }
        total += Double(i)
        Println(total)
        if i == 0 || Double(i) == 100 { break }
    }
    for total < 30 { total += 1 }
    for i := 1..<1 { Println(i) }
    for i := 9223372036854775806..9223372036854775807 { Println(i) }
    Println(total)
}`

func TestBytecodeExactBudgetParity(t *testing.T) {
	path := source(t, t.TempDir(), "main.nutria", vmBudgetProgram)
	for limit := 1; limit <= 200; limit++ {
		var tree, vm bytes.Buffer
		a := RunWithOptions(path, &tree, RunOptions{MaxSteps: limit, IncludeSource: true})
		b := RunWithOptions(path, &vm, RunOptions{MaxSteps: limit, IncludeSource: true, ExperimentalBytecode: true})
		if tree.String() != vm.String() || !reflect.DeepEqual(a, b) {
			t.Fatalf("limit %d: tree=%q %v; vm=%q %v", limit, tree.String(), a, vm.String(), b)
		}
	}
	var m machine
	m.bytecode = newBytecodeState()
	entry := m.prepare(path, io.Discard, true)
	m.call(entry, entry.decl.Name.At, nil)
	if m.bytecode.plans[entry] == nil || m.bytecode.executed < 2 {
		t.Fatal("budget test did not exercise VM calls")
	}
}

func TestBytecodeBudgetCrossesFallbackBoundary(t *testing.T) {
	const program = `pkg main
fun Sum(n) {
    let total = 0
    for i := 1..n { total += i }
    ret total
}
fun Main() {
    Println("before")
    let args = [6]
    Println(Sum(args[0]))
    Println("after")
}
`
	path := source(t, t.TempDir(), "main.nutria", program)
	for n := 1; n <= 70; n++ {
		var tree, vm bytes.Buffer
		original := RunWithOptions(path, &tree, RunOptions{MaxSteps: n, IncludeSource: true})
		candidate := RunWithOptions(path, &vm, RunOptions{MaxSteps: n, IncludeSource: true, ExperimentalBytecode: true})
		if tree.String() != vm.String() || !reflect.DeepEqual(original, candidate) {
			t.Fatalf("limit %d: tree=%q %v; VM=%q %v", n, tree.String(), original, vm.String(), candidate)
		}
	}
}
func TestBytecodeRuntimeParityAndFallback(t *testing.T) {
	cases := []string{
		"fun Work(n) { ret n + 1 }\nfun Main() { Println(Work(9223372036854775807)) }",
		"fun Work(n: Int) { ret n }\nfun Main() { Println(Work(\"no\")) }",
		"fun Work() Int { ret \"no\" }\nfun Main() { Work() }",
		"fun Work(n: Int) Int { if n == 0 { ret 0 } }\nfun Main() { Work(1) }",
		"fun Work(n) { if n { ret 0 } }\nfun Main() { Work(1) }",
		"fun Work() { ret Work() }\nfun Main() { Work() }",
		"fun Work(n) { ret n }\nfun Main() { Work(fun() { ret 1 }) }",
		"import strconv\nfun Value() { ret strconv.TryParseInt(\"bad\") }\nfun Main() { Value() }",
		"fun Work(n) { let x = 2; if n > 0 { let x = 4; Println(x) }; ret x }\nfun Main() { Println(Work(1)) }",
	}
	for i, src := range cases {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			path := source(t, t.TempDir(), "main.nutria", "pkg main\n"+src+"\n")
			var tree, vm bytes.Buffer
			a := RunWithOptions(path, &tree, RunOptions{IncludeSource: true})
			b := RunWithOptions(path, &vm, RunOptions{IncludeSource: true, ExperimentalBytecode: true})
			if tree.String() != vm.String() || !reflect.DeepEqual(a, b) {
				t.Fatalf("tree=%q %v; vm=%q %v", tree.String(), a, vm.String(), b)
			}
		})
	}
	path := source(t, t.TempDir(), "main.nutria", `pkg main
fun Double(n) { ret n * 2 }
fun Main() {
    Println("once")
    let xs = [4]
    Println(Double(xs[0]))
}`)
	var out bytes.Buffer
	m := machine{bytecode: newBytecodeState()}
	entry := m.prepare(path, &out, true)
	m.call(entry, entry.decl.Name.At, nil)
	if out.String() != "once\n8\n" || m.bytecode.plans[entry] != nil || m.bytecode.executed != 1 {
		t.Fatalf("fallback repeated effects or missed eligible callee: %q (%d VM calls)", out.String(), m.bytecode.executed)
	}
}

func BenchmarkBytecodeExperiment(b *testing.B) {
	for _, fixture := range []struct{ name, src string }{
		{"LoopCalls", loopCallsProgram + "\nfun Main() { Println(Work()) }\n"},
		{"Fractal128", fmt.Sprintf(fractalProgram, 128)},
	} {
		b.Run(fixture.name, func(b *testing.B) {
			path := filepath.Join(b.TempDir(), "main.nutria")
			if err := os.WriteFile(path, []byte(fixture.src), 0600); err != nil {
				b.Fatal(err)
			}
			var baseline bytes.Buffer
			var tree machine
			entry := tree.prepare(path, &baseline, true)
			tree.call(entry, entry.decl.Name.At, nil)
			for _, name := range []string{"Tree", "Compact", "VM"} {
				vm := name != "Tree"
				b.Run(name, func(b *testing.B) {
					run := func(m *machine, entry *function) error {
						var err error
						func() { defer m.captureDiagnostic(&err); m.call(entry, entry.decl.Name.At, nil) }()
						return err
					}
					var out bytes.Buffer
					var m machine
					if vm {
						m.bytecode = newBytecodeState()
						m.bytecode.compactOnly = name == "Compact"
					}
					entry := m.prepare(path, &out, true)
					if err := run(&m, entry); err != nil {
						b.Fatal(err)
					}
					if !bytes.Equal(out.Bytes(), baseline.Bytes()) || tree.steps != m.steps {
						b.Fatal("benchmark parity failed")
					}
					if vm && (m.bytecode.executed == 0 || m.bytecode.plans[entry] == nil) {
						b.Fatal("benchmark did not lower entry")
					}
					steps := m.steps
					b.ReportAllocs()
					b.ResetTimer()
					for i := 0; i < b.N; i++ {
						out.Reset()
						m.steps, m.written = 0, 0
						if err := run(&m, entry); err != nil {
							b.Fatal(err)
						}
					}
					b.ReportMetric(float64(steps), "billed-steps/op")
				})
			}
		})
	}
}

// Lower only: parsing and validation are already done. This gives the
// incremental first-use cost separately from warm dispatch.
func BenchmarkBytecodeLowering(b *testing.B) {
	for _, fixture := range []struct{ name, src string }{
		{"LoopCalls", loopCallsProgram + "\nfun Main() { Println(Work()) }\n"},
		{"Fractal128", fmt.Sprintf(fractalProgram, 128)},
	} {
		b.Run(fixture.name, func(b *testing.B) {
			path := filepath.Join(b.TempDir(), "main.nutria")
			if err := os.WriteFile(path, []byte(fixture.src), 0600); err != nil {
				b.Fatal(err)
			}
			var m machine
			pkg, _ := m.preparePackage(path, io.Discard, false)
			names := []string{"Main"}
			if fixture.name == "LoopCalls" {
				names = append(names, "Work", "Double")
			}
			functions := make([]*function, len(names))
			for i, name := range names {
				functions[i] = pkg.funcs[name]
			}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				for _, fn := range functions {
					if lowerBytecode(fn) == nil {
						b.Fatal("fixture became ineligible")
					}
				}
			}
		})
	}
}

func TestTaggedBytecodeIntegerSemantics(t *testing.T) {
	cases := []struct{ expression, want, diagnostic string }{
		{"9007199254740993 + 2", "9007199254740995\n", ""},
		{"-9223372036854775808 % -1", "0\n", ""},
		{"-9223372036854775808 / -1", "", "integer overflow"},
		{"9223372036854775807 + 1", "", "integer overflow"},
		{"-9223372036854775808 - 1", "", "integer overflow"},
		{"9223372036854775807 * 2", "", "integer overflow"},
		{"-9223372036854775808 * -1", "", "integer overflow"},
		{"9223372036854775807 / 0", "", "division by zero"},
		{"(-9223372036854775808) << 1", "", "integer overflow"},
		{"9007199254740993 == 9007199254740992", "false\n", ""},
		{"(9007199254740992 | 1) == 9007199254740993", "true\n", ""},
		{"(6 & 3) ^ 7", "5\n", ""},
		{"true == 1", "false\n", ""},
		{"\"a\" + \"b\"", "ab\n", ""},
	}
	for _, c := range cases {
		t.Run(c.expression, func(t *testing.T) {
			path := source(t, t.TempDir(), "main.nutria", "pkg main\nfun Main() { Println("+c.expression+") }\n")
			var out bytes.Buffer
			var m machine
			m.bytecode = newBytecodeState()
			entry := m.prepare(path, &out, true)
			err := func() (err error) {
				defer m.captureDiagnostic(&err)
				m.call(entry, entry.decl.Name.At, nil)
				return nil
			}()
			if m.bytecode.executed != 1 || out.String() != c.want {
				t.Fatalf("expected tagged execution and output %q, got execution=%d %q: %v", c.want, m.bytecode.executed, out.String(), err)
			}
			if c.diagnostic == "" {
				if err != nil {
					t.Fatal(err)
				}
			} else if err == nil || !strings.Contains(err.Error(), c.diagnostic) {
				t.Fatalf("expected %q, got %v", c.diagnostic, err)
			}
		})
	}
}
