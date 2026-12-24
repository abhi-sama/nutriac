//go:build nutria_experimental_vm && nutria_experimental_typed_loop && !js && !wasip1

// Copyright 2026 Naren Yellavula
// SPDX-License-Identifier: Apache-2.0

package compiler

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"reflect"
	"strings"
	"testing"
)

func hybridRun(path string, mode string, budget int) (m machine, out string, err error) {
	var buf bytes.Buffer
	if budget != 0 {
		m.stepBudgetDelta = budget - DefaultRunSteps
	}
	switch mode {
	case "typed":
		m.typedLoopMode = true
	case "vm":
		m.enableBytecode(true)
		m.typedLoopMode = false
	case "hybrid":
		m.enableBytecode(true)
	}
	func() {
		defer m.captureDiagnostic(&err)
		entry := m.prepare(path, &buf, true)
		m.call(entry, entry.decl.Name.At, nil)
	}()
	return m, buf.String(), err
}

func TestHybridExecutorSelection(t *testing.T) {
	cases := []struct {
		name, program         string
		hits, listHits, minVM int
	}{
		{"range and direct call", `fun Work(n, seed) {
            let total = seed
            for i := 1..n { total += i*i }
            return total
        }
        fun Main() { Println(Work(100, 0)) }`, 1, 0, 2},
		{"branch", `fun Work(n) {
            let total = 0
            for i := 0..<n {
                if i%3 == 0 { total += i*2 } else { total -= i }
            }
            return total
        }
        fun Main() { Println(Work(100)) }`, 1, 0, 2},
		{"float tree fallback", `fun Work(n, seed) {
            let x = seed
            for i := 1..n { x = x*0.9999 + 0.005 }
            return x
        }
        fun Main() { Println(Work(100, 0.5)) }`, 1, 0, 0},
		{"list", `import collections/list
        fun Work(xs) {
            let x = 0
            for v := xs { x += v }
            return x
        }
        fun Main() { let xs = []; for i := 1..80 { list.Append(xs, i) }; Println(Work(xs)) }`, 1, 1, 0},
		{"general calls", `fun Twice(x) { return x*2 }
        fun Main() {
            let sum = 0
            for i := 1..100 { sum += Twice(i) }
            Println(sum)
        }`, 0, 0, 101},
		{"lexical scope", `fun Work(n, outside) {
            let sum = 0
            if n > 0 {
                let inner = 1
                for i := 1..n { inner += i }
                Println(inner)
            }
            Println(outside)
            return sum
        }
        fun Main() { Println(Work(100, 99)) }`, 1, 0, 2},
		{"large binding frame", `fun Work(n) {
            let a = 1; let b = 2; let c = 3; let d = 4; let e = 5
            let f = 6; let g = 7; let h = 8; let total = 0
            for i := 1..n { total += i+a+b+c+d+e+f+g+h }
            return total
        }
        fun Main() { Println(Work(100)) }`, 1, 0, 2},
		{"nested eligible range", `fun Work(n) {
            let sum = 0
            for j := 1..2 {
                for i := 1..n { sum += i*j }
            }
            return sum
        }
        fun Main() { Println(Work(100)) }`, 2, 0, 2},
		{"closure", `fun Main() {
            let offset = 7
            let f = fun(x) { return x+offset }
            Println(f(2))
        }`, 0, 0, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := source(t, t.TempDir(), "main.nutria", "pkg main\n"+tc.program+"\n")
			ref, want, err := hybridRun(path, "tree", 0)
			if err != nil {
				t.Fatal(err)
			}
			for _, mode := range []string{"vm", "typed", "hybrid"} {
				m, got, err := hybridRun(path, mode, 0)
				if err != nil || got != want || m.steps != ref.steps {
					t.Fatalf("%s: output %q/%q; steps %d/%d; err %v", mode, got, want, m.steps, ref.steps, err)
				}
				if mode == "hybrid" && (m.typedLoopHits != tc.hits || m.typedLoopListHits != tc.listHits || m.bytecode.executed < tc.minVM) {
					t.Fatalf("typed=%d list=%d VM=%d", m.typedLoopHits, m.typedLoopListHits, m.bytecode.executed)
				}
			}
		})
	}
}

func TestHybridThresholdAndDynamicRetry(t *testing.T) {
	path := source(t, t.TempDir(), "main.nutria", `pkg main
fun Work(n, seed) {
    let x = seed
    for i := 1..n { x += seed }
    return x
}
fun Main() {
    Println(Work(63, 1))
    Println(Work(64, "a"))
    Println(Work(64, 1))
    Println(Work(64, 0.5))
    Println(Work(64, 1))
}`)
	ref, want, err := hybridRun(path, "tree", 0)
	m, got, gotErr := hybridRun(path, "hybrid", 0)
	if err != nil || gotErr != nil || want != got || ref.steps != m.steps || m.typedLoopHits != 3 ||
		m.typedLoopStructuralChecks != 1 || m.typedLoopLowerings != 3 || m.bytecode.executed != 5 {
		t.Fatalf("tree=%q %v hybrid=%q %v steps=%d/%d typed=%d shape=%d lower=%d vm=%d", want, err, got, gotErr, ref.steps, m.steps, m.typedLoopHits, m.typedLoopStructuralChecks, m.typedLoopLowerings, m.bytecode.executed)
	}
	// Tiny, empty and descending ranges must not initiate typed planning.
	for _, bounds := range []string{"1..63", "1..<1", "64..1", "1..100..2"} {
		path := source(t, t.TempDir(), "main.nutria", fmt.Sprintf("pkg main\nfun Main() { let x = 0; for i := %s { x += i }; Println(x) }\n", bounds))
		ref, want, err := hybridRun(path, "tree", 0)
		m, got, gotErr := hybridRun(path, "hybrid", 0)
		if err != nil || gotErr != nil || want != got || ref.steps != m.steps || m.typedLoopStructuralChecks != 0 || m.typedLoopHits != 0 || m.bytecode.executed != 1 {
			t.Fatalf("%s: %q/%q %v/%v checks=%d hits=%d vm=%d", bounds, got, want, gotErr, err, m.typedLoopStructuralChecks, m.typedLoopHits, m.bytecode.executed)
		}
	}
}

func TestHybridExactFailureAndBudgetParity(t *testing.T) {
	for _, expression := range []string{"i*i", "9223372036854775807", "20/(i-65)"} {
		path := source(t, t.TempDir(), "main.nutria", fmt.Sprintf(`pkg main
fun Bound() { Println("bound"); return 80 }
fun Work() {
    Println("before")
    let total = 0
    for i := 1..Bound() { total += %s }
    Println("after")
    return total
}
fun Main() { Println(Work()) }
`, expression))
		for _, limit := range []int{1, 8, 14, 20, 32, 64, 127, 256, 400, 480, 511, 600, 640, 700, 801, 1000, 0} {
			ref, want, err := hybridRun(path, "tree", limit)
			m, got, gotErr := hybridRun(path, "hybrid", limit)
			if got != want || !reflect.DeepEqual(err, gotErr) || ref.steps != m.steps {
				t.Fatalf("%s limit=%d tree=%q %v (%d) hybrid=%q %v (%d)", expression, limit, want, err, ref.steps, got, gotErr, m.steps)
			}
			// Test the actual native API activation as well as internal
			// counters. Zero is the default execution budget.
			var api bytes.Buffer
			apiErr := RunWithOptions(path, &api, RunOptions{ExperimentalBytecode: true, IncludeSource: true, MaxSteps: limit})
			var oracle bytes.Buffer
			oracleErr := RunWithOptions(path, &oracle, RunOptions{IncludeSource: true, MaxSteps: limit})
			if api.String() != oracle.String() || !reflect.DeepEqual(apiErr, oracleErr) {
				t.Fatalf("API budget %d: %q %v versus %q %v", limit, api.String(), apiErr, oracle.String(), oracleErr)
			}
		}
	}
}

func TestHybridCancellableContextUsesOrdinaryMetering(t *testing.T) {
	path := source(t, t.TempDir(), "main.nutria", `pkg main
fun Main() {
    let total = 0
    for i := 1..100 { total += i }
    Println(total)
}`)
	ref, _, err := hybridRun(path, "tree", 0)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var m machine
	m.enableBytecode(true)
	entry := m.prepare(path, io.Discard, true)
	m.embedded = &embeddedRun{ctx: ctx, done: ctx.Done()}
	m.call(entry, entry.decl.Name.At, nil)
	if m.steps != ref.steps || m.typedLoopHits != 0 || m.bytecode.executed != 1 {
		t.Fatalf("cancellable run steps=%d/%d typed=%d vm=%d", m.steps, ref.steps, m.typedLoopHits, m.bytecode.executed)
	}
}

func TestHybridBridgeOnlyReferencedSlots(t *testing.T) {
	// The loop evaluates its range before handoff. Neither the range bound
	// nor unrelated values that remain live after it are typed inputs.
	for _, gate := range []bool{false, true} {
		var src strings.Builder
		fmt.Fprintf(&src, "pkg main\nfun Main() {\nlet gate = %t\nlet total = 0\nlet alternate = 1\nlet delta = 3\nlet limit = 80\n", gate)
		for i := 0; i < 32; i++ {
			fmt.Fprintf(&src, "let unrelated%d = %d\n", i, 300+i)
		}
		src.WriteString(`for i := 1..limit {
            if gate { total += delta*i } else { alternate += delta }
        }
        Println(total)
        Println(alternate)
        Println(delta)
        Println(limit)
        Println(unrelated31)
        }`)
		path := source(t, t.TempDir(), "main.nutria", src.String())
		ref, want, err := hybridRun(path, "tree", 0)
		if err != nil {
			t.Fatal(err)
		}
		var m machine
		var out bytes.Buffer
		m.enableBytecode(true)
		entry := m.prepare(path, &out, true)
		plan := m.bytecodePlan(entry)
		if plan == nil || len(plan.ranges) != 1 || plan.ranges[0].typed == nil {
			t.Fatal("missing typed range bridge")
		}
		bindings := plan.ranges[0].typed.bindings
		actual := make(map[string]bool, len(bindings))
		for _, binding := range bindings {
			actual[binding.name] = binding.written
		}
		expected := map[string]bool{"gate": false, "total": true, "alternate": true, "delta": false}
		if len(bindings) != len(expected) || !reflect.DeepEqual(actual, expected) {
			t.Fatalf("bridge bindings = %v; want %v", actual, expected)
		}
		m.call(entry, entry.decl.Name.At, nil)
		if out.String() != want || m.steps != ref.steps || m.typedLoopHits != 1 || m.bytecode.executed != 1 {
			t.Fatalf("output=%q/%q steps=%d/%d typed=%d vm=%d", out.String(), want, m.steps, ref.steps, m.typedLoopHits, m.bytecode.executed)
		}
	}
}

// The VM can fall back to the reference evaluator even while both
// experiments are enabled. An unreachable list literal keeps this function
// unsupported by the VM but does not allocate when evaluated.
func TestHybridFallbackCallFrameAllocation(t *testing.T) {
	path := source(t, t.TempDir(), "main.nutria", `pkg main
fun Work(n) { if false { let unused = [] }; return n }
fun Main() {}
`)
	var m machine
	m.enableBytecode(true)
	entry := m.prepare(path, io.Discard, true)
	fn := entry.pkg.funcs["Work"]
	args := []any{int64(7)}
	if got := m.call(fn, fn.decl.Name.At, args); got != args[0] || m.bytecode.plans[fn] != nil || m.bytecode.executed != 0 {
		t.Fatalf("expected VM fallback, result %v, VM calls=%d", got, m.bytecode.executed)
	}
	steps := m.steps
	allocs := testing.AllocsPerRun(1000, func() {
		m.steps = 0
		if got := m.call(fn, fn.decl.Name.At, args); got != args[0] || m.steps != steps {
			panic("fallback call parity changed")
		}
	})
	if allocs != 0 || m.typedLoopHits != 0 || m.bytecode.executed != 0 {
		t.Fatalf("fallback call allocations=%.2f typed=%d VM=%d", allocs, m.typedLoopHits, m.bytecode.executed)
	}
}
