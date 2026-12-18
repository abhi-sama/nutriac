package compiler

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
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
