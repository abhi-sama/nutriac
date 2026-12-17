package compiler

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/nutria-lang/nutriac/token"
)

func TestListIndexAssignment(t *testing.T) {
	entry := source(t, t.TempDir(), "main.nutria", `pkg main
import collections/list
fun Main() {
    let xs = [1, 2, 3]
    let alias = xs
    for item := xs {
        if item == 1 { alias[1] = 9 }
        Println(item)
    }
    for i, item := alias {
        if i == 0 { xs[1] += 4 }
        Println(i, item)
    }
    alias[0] = "value"
    list.Append(alias, 4)
    Println(xs[0], Len(xs), list.Pop(xs), Len(alias))
}
`)
	var out bytes.Buffer
	const want = "1\n9\n3\n0 1\n1 13\n2 3\nvalue 4 4 3\n"
	if err := Run(entry, &out); err != nil || out.String() != want {
		t.Fatalf("run=%v, got %q, want %q", err, out.String(), want)
	}
}

func TestListCompoundTargetResolvedOnceAndReadBeforeRHS(t *testing.T) {
	entry := source(t, t.TempDir(), "main.nutria", `pkg main
fun receiver(refs) {
    Println("receiver")
    ret refs["current"]
}
fun index() {
    Println("key")
    ret 0
}
fun delta(original, refs) {
    Println("right")
    original[0] = 100
    refs["current"] = [900]
    ret 2
}
fun Main() {
    let original = [10]
    let refs = {"current": original}
    receiver(refs)[index()] += delta(original, refs)
    Println(original[0], refs["current"][0])
}
`)
	var out bytes.Buffer
	const want = "receiver\nkey\nright\n12 900\n"
	if err := Run(entry, &out); err != nil || out.String() != want {
		t.Fatalf("run=%v, got %q, want %q", err, out.String(), want)
	}
}

func TestListIndexAssignmentDiagnostics(t *testing.T) {
	for _, tc := range []struct {
		name, body, wantCode, wantMessage, wantOutput string
	}{
		{"empty", `let xs = []; xs[0] = 1`, token.IndexBounds, "list index 0 out of bounds (length 0)", ""},
		{"negative", `let xs = [0]; xs[-1] = 1`, token.IndexBounds, "list index -1 out of bounds", ""},
		{"end is not append", `let xs = [0]; xs[Len(xs)] = 1`, token.IndexBounds, "list index 1 out of bounds", ""},
		{"integer required", `let xs = [0]; xs[0.0] = 1`, "", "list index must be an integer", ""},
		{"plain invalid index blocks RHS append", `let xs = [0]; xs[1] = grow(xs)`, token.IndexBounds, "list index 1 out of bounds", ""},
		{"compound invalid index blocks RHS", `let xs = [0]; xs[1] += shrink(xs)`, token.IndexBounds, "list index 1 out of bounds", ""},
		{"compound rechecks at write", `let xs = [0]; let alias = xs; xs[0] += shrink(alias)`, token.IndexBounds, "list index 0 out of bounds (length 0)", "right\n"},
		{"operator checked before compound write", `let xs = ["text"]; xs[0] += shrink(xs)`, token.InvalidArithmeticOperands, "not defined for string and integer", "right\n"},
		{"plain rechecks at write", `let xs = [0]; let alias = xs; xs[0] = shrink(alias)`, token.IndexBounds, "list index 0 out of bounds (length 0)", "right\n"},
		{"closures not storable", `let xs = [0]; xs[0] = fun() {}`, token.InvalidClosure, "cannot store a closure in a collection", ""},
		{"sorting input not mutable", `let xs = []; list.Append(xs, xs); list.Append(xs, xs); list.Sorted(xs, compare)`, "", "cannot replace an item in the input list during sorting", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			entry := source(t, t.TempDir(), "main.nutria", `pkg main
import collections/list
fun shrink(xs) { Println("right"); list.Pop(xs); ret 1 }
fun grow(xs) { Println("right"); list.Append(xs, 1); ret 1 }
fun compare(a, b) { a[0] = 9; ret false }
fun Main() { `+tc.body+" }\n")
			var out bytes.Buffer
			var diag *token.Diagnostic
			err := RunWithSource(entry, &out)
			if !errors.As(err, &diag) || (tc.wantCode != "" && diag.Code != tc.wantCode) ||
				!strings.Contains(diag.Message, tc.wantMessage) || out.String() != tc.wantOutput {
				t.Fatalf("run=%v (%+v), output %q; want code=%q message=%q output=%q", err, diag, out.String(), tc.wantCode, tc.wantMessage, tc.wantOutput)
			}
		})
	}
}

func TestListIndexAssignmentREPL(t *testing.T) {
	var out bytes.Buffer
	repl, err := NewREPL(t.TempDir(), &out)
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{`let xs = [10]`, `xs[0] = 12`, `xs[0] *= 3`, `xs[0] |= 1`} {
		if err := repl.Eval(line); err != nil {
			t.Fatalf("%s: %v", line, err)
		}
	}
	if err := repl.Eval(`xs[0] /= 0`); err == nil || !strings.Contains(err.Error(), "division by zero") {
		t.Fatalf("unexpected diagnostic: %v", err)
	}
	if err := repl.Eval(`xs[0]`); err != nil || out.String() != "37\n" {
		t.Fatalf("run=%v, got %q", err, out.String())
	}
}

func BenchmarkIndexedCompoundUpdates(b *testing.B) {
	// Compare the same slot updates against the existing Dict operation.
	variants := []struct {
		name    string
		literal string
	}{
		{"List", "[0, 0, 0, 0]"},
		{"Dict", "{0: 0, 1: 0, 2: 0, 3: 0}"},
	}
	for _, v := range variants {
		b.Run(v.name, func(b *testing.B) {
			run, m := benchRunnerWithMachine(b, `pkg main
fun Work() {
    let xs = `+v.literal+`
    for i := 0..<1024 { xs[i % 4] += 1 }
    ret xs[0] + xs[1] + xs[2] + xs[3]
}
`)
			if got := run(); got != int64(1024) {
				b.Fatalf("got %v, want 1024", got)
			}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				run()
			}
			b.ReportMetric(float64(m.steps), "steps/op")
		})
	}
}
