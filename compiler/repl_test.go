package compiler

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nutria-lang/nutriac/token"
)

func TestREPLStateBudgetHandlesAliasesAndCycles(t *testing.T) {
	x := &list{}
	d := newOrdered(false)
	x.items = []any{x, d}
	d.put("loop", x)
	if !replStateFits(map[string]any{"list": x, "alias": x, "dict": d}, nil) {
		t.Fatal("small shared cycle was rejected")
	}
	if replStateFits(map[string]any{"nested": &list{items: make([]any, 0, replStateLimit/16)}}, nil) {
		t.Fatal("large empty capacity was not counted")
	}
}

func TestREPLStateBudgetEndsOnlyTheOverLimitSession(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "big.txt"), []byte(strings.Repeat("a", sourceLimit)), 0600); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	session, err := NewREPL(root, &out)
	if err != nil {
		t.Fatal(err)
	}
	for i, line := range []string{"import io/text", "import collections/list", "let xs = []"} {
		if err := session.Eval(line); err != nil {
			t.Fatalf("startup %d: %v", i, err)
		}
	}
	for i := 0; i < 20; i++ {
		err = session.Eval(`let _ = list.Append(xs, text.Load("big.txt"))`)
		if err != nil {
			break
		}
	}
	if !errors.Is(err, ErrREPLStateLimit) {
		t.Fatalf("expected state budget failure, got %v", err)
	}
	if err := session.Eval("99"); !errors.Is(err, ErrREPLStateLimit) || out.Len() != 0 {
		t.Fatalf("exhausted session executed again: %v, %s", err, out.String())
	}
	next, err := NewREPL(root, &out)
	if err != nil {
		t.Fatal(err)
	}
	if err := next.Eval("2 + 3"); err != nil || out.String() != "5\n" {
		t.Fatalf("new session failed: %v, %s", err, out.String())
	}
}

func TestREPLChecksRetainedStateAfterNestedMutationAndError(t *testing.T) {
	var out bytes.Buffer
	r, err := NewREPL(t.TempDir(), &out)
	if err != nil {
		t.Fatal(err)
	}
	xs := &list{}
	locals := r.frame.scopes[0]
	locals["xs"], locals["alias"] = xs, xs
	locals["big"] = strings.Repeat("a", 9<<20)
	if err := r.Eval("import collections/list"); err != nil {
		t.Fatal(err)
	}
	if err := r.Eval("1 + 1"); err != nil || out.String() != "2\n" {
		t.Fatalf("read-only expression: %v, %q", err, out.String())
	}
	if err := r.Eval("list.Append(alias, big) == (1 / 0)"); !errors.Is(err, ErrREPLStateLimit) {
		t.Fatalf("nested mutation must enforce budget even on evaluation error, got %v", err)
	}
	if len(xs.items) != 1 || !r.closed {
		t.Fatal("expected the append to have run and the exhausted session to close")
	}
}

func TestREPLStateBudgetChargesOnlyDistinctContainers(t *testing.T) {
	large := &list{items: make([]any, 0, replStateLimit/32)}
	wrapped := &tupleValue{items: []any{inputResult{value: large}, large}}
	dict := newOrdered(false)
	dict.put("wrapped", wrapped)
	dict.put("cycle", dict)
	if !replStateFits(map[string]any{"dict": dict, "alias": large}, nil) {
		t.Fatal("shared container capacity should be charged only once")
	}
	dict.put("distinct", &list{items: make([]any, 0, replStateLimit/32)})
	if replStateFits(map[string]any{"dict": dict, "alias": large}, nil) {
		t.Fatal("distinct retained capacity should exhaust the budget")
	}
}

func TestREPLNamedFunctionsUseSessionPackageScope(t *testing.T) {
	var out bytes.Buffer
	r, err := NewREPL(t.TempDir(), &out)
	if err != nil {
		t.Fatal(err)
	}
	submit := func(source string) error {
		t.Helper()
		more, err := r.SubmitInteractive(source, "", nil)
		if more {
			t.Fatalf("unexpected incomplete submission: %q, %v", source, err)
		}
		return err
	}
	for _, src := range []string{
		"let name = \"prompt only\"",
		"fun Double(n: Int) Int {\n  ret n * 2\n}",
		"fun Sum(n: Int) Int {\n  if n == 0 { ret 0 }\n  ret Double(n) + Sum(n - 1)\n}",
		"Sum(3)",
	} {
		if err := submit(src); err != nil {
			t.Fatalf("%s: %v", src, err)
		}
	}
	if out.String() != "12\n" {
		t.Fatalf("got %q", out.String())
	}
	for _, tc := range []struct{ source, diagnostic string }{
		{"fun Sum(n) { ret 99 }", "duplicate session function"},
		{"let Sum = 1", "conflicts with a session function"},
		{"let (a, Sum) = (1, 2)", "conflicts with a session function"},
		{"import math as Sum", "conflicts with a session function"},
		{"fun ReadName() { ret name }", "undefined name name"},
		{"fun Bad(n: Nope) { ret n }", "unknown parameter contract"},
		{"ReadName()", "undefined name ReadName"},
		{"Bad(1)", "undefined name Bad"},
		{"Double(\"bad\")", "Int"},
	} {
		if err := submit(tc.source); err == nil || !strings.Contains(err.Error(), tc.diagnostic) {
			t.Errorf("%q: %v; want %q", tc.source, err, tc.diagnostic)
		}
	}
	if err := submit("fun ReadName(name: String) String { ret name }"); err != nil {
		t.Fatalf("a rejected declaration should not reserve its name: %v", err)
	}
	if err := submit("ReadName(name)"); err != nil || out.String() != "12\n\"prompt only\"\n" {
		t.Fatalf("explicit argument should work: %q, %v", out.String(), err)
	}
}

func TestREPLIncompleteAndFunctionRuntimeDiagnostics(t *testing.T) {
	var out bytes.Buffer
	r, err := NewREPL(t.TempDir(), &out)
	if err != nil {
		t.Fatal(err)
	}
	if more, err := r.SubmitInteractive("fun Explode() Int {", "", nil); !more || err == nil {
		t.Fatalf("open brace should continue: %t, %v", more, err)
	}
	if _, err := r.SubmitInteractive("Explode()", "", nil); err == nil ||
		!strings.Contains(err.Error(), "undefined name Explode") {
		t.Fatalf("unfinished function must not be visible: %v", err)
	}
	if more, err := r.SubmitInteractive("fun Explode() Int {\n    ret 1 / 0\n}", "", nil); more || err != nil {
		t.Fatalf("definition failed: %t, %v", more, err)
	}
	var d *token.Diagnostic
	if _, err := r.SubmitInteractive("Explode()", "", nil); !errors.As(err, &d) ||
		d.At.File != "<repl:1>" || d.At.Line != 2 || d.SourceLine != "    ret 1 / 0" {
		t.Fatalf("want saved definition error, got %#v (%v)", d, err)
	}
	if err := r.Eval("fun PipeOnly() { ret 1 }"); err == nil {
		t.Fatal("one-line Eval unexpectedly accepted a new function declaration")
	}
}

func TestREPLFunctionKeepsNormalBodyGrammarAcrossCalls(t *testing.T) {
	var out bytes.Buffer
	r, err := NewREPL(t.TempDir(), &out)
	if err != nil {
		t.Fatal(err)
	}
	for _, src := range []string{
		"import collections/list",
		`fun Sorted() List {
    let (
        xs = [3, 1, 2]
        direction = 1
        less = fun(a, b) { ret a * direction < b * direction }
    )
    direction = -1
    ret list.Sorted(xs, less)
}`,
		"Sorted()",
		"Sorted()",
	} {
		if more, err := r.SubmitInteractive(src, "", nil); more || err != nil {
			t.Fatalf("%s: incomplete=%t, err=%v", src, more, err)
		}
	}
	if out.String() != "[1, 2, 3]\n[1, 2, 3]\n" {
		t.Fatalf("unexpected result: %q", out.String())
	}
}
