package compiler

import (
	"bytes"
	"errors"
	"io"
	"testing"

	"github.com/nutria-lang/nutriac/token"
)

func TestCheckImportedArgumentCountsUsesCurrentDeclaration(t *testing.T) {
	root := t.TempDir()
	entry := source(t, root, "main.nutria", `pkg main
import helpers as h
fun Main() { h.Sum(1, 2); h.Sum(); h.Sum(1, 2, 3) }`)
	dep := source(t, root, "helpers/helper.nutria", "pkg helpers\nfun Sum(a, b) { ret a + b }")
	got := Check(entry, nil).Diagnostics
	if len(got) != 2 || got[0].Code != token.ArgumentCount || got[1].Code != token.ArgumentCount ||
		got[0].Range[1] >= got[1].Range[1] {
		t.Fatalf("want two sorted arity errors, got %v", got)
	}
	overlay := map[string]string{dep: "pkg helpers\nfun Sum(a, b, c) { ret a + b + c }"}
	got = Check(entry, overlay).Diagnostics
	if len(got) != 2 || got[0].Code != token.ArgumentCount ||
		got[0].Message != "Sum expects 3 arguments, got 2" || got[1].Code != token.ArgumentCount ||
		got[1].Message != "Sum expects 3 arguments, got 0" {
		t.Fatalf("want overlay arity, got %v", got)
	}
}

func TestArgumentCountsDoNotGuessDynamicTargets(t *testing.T) {
	entry := source(t, t.TempDir(), "main.nutria", `pkg main
fun F(a, b) { ret a + b }
fun One(x) { ret x }
fun Main() {
    let F = One
    Println(F(7))
    let callback = One
    callback()
}
`)
	if got := Check(entry, nil).Diagnostics; len(got) != 0 {
		t.Fatalf("over-eager checker: %v", got)
	}
	var out bytes.Buffer
	var d *token.Diagnostic
	if err := Run(entry, &out); !errors.As(err, &d) ||
		d.Code != token.ArgumentCount || out.String() != "7\n" {
		t.Fatalf("wanted dynamic arity error after printing, got %q, %v", &out, err)
	}
}

func TestWrongArgumentCountDoesNotChangeRuntimeEvaluationOrder(t *testing.T) {
	entry := source(t, t.TempDir(), "main.nutria", `pkg main
fun Start() { Println("argument ran"); ret 1 }
fun NoArgs() { Println("callee ran") }
fun Main() { NoArgs(Start()) }
`)
	got := Check(entry, nil).Diagnostics
	if len(got) != 1 || got[0].Code != token.ArgumentCount {
		t.Fatalf("wanted preflight arity error, got %v", got)
	}
	var out bytes.Buffer
	var d *token.Diagnostic
	if err := Run(entry, &out); !errors.As(err, &d) ||
		d.Code != token.ArgumentCount || out.String() != "argument ran\n" {
		t.Fatalf("runtime changed evaluation: %q, %v", &out, err)
	}
}

func TestMethodArgumentCountDoesNotIncludeReceiver(t *testing.T) {
	entry := source(t, t.TempDir(), "main.nutria", `pkg main
rec Box { x }
Box::Plus(self, n) { ret self.x + n }
fun Main() { let b = Box { x: 1 }; b.Plus() }
`)
	if got := Check(entry, nil).Diagnostics; len(got) != 0 {
		t.Fatalf("unexpected method preflight diagnostic: %v", got)
	}
	var d *token.Diagnostic
	if err := Run(entry, io.Discard); !errors.As(err, &d) ||
		d.Code != token.ArgumentCount || d.Message != "Plus expects 1 arguments, got 0" {
		t.Fatalf("unexpected method count diagnostic: %v", err)
	}
}

func TestCheckSkipsArityForAmbiguousDeclarations(t *testing.T) {
	root := t.TempDir()
	entry := source(t, root, "main.nutria", `pkg main
fun F() {}
fun F(x) {}
fun Main() { F(1) }
`)
	got := Check(entry, nil).Diagnostics
	if len(got) != 1 || got[0].Message != "duplicate function F" {
		t.Fatalf("want only the declaration error, got %v", got)
	}
}
