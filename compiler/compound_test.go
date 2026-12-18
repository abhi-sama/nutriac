package compiler

import (
	"bytes"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nutria-lang/nutriac/token"
)

func TestCompoundArithmetic(t *testing.T) {
	entry := source(t, t.TempDir(), "main.nutria", `pkg main
fun adjusted(param: Int) {
    param -= 2
    ret param
}
fun Main() {
    let total = 0
    for i := 1..3 {
        total += i
    }
    total *= 5
    total -= 2
    total /= 3
    total %= 4
    let d = {"a": 1, "b": 3}
    for key := d {
        d[key] += 3
        d[key] -= 2
        d[key] *= 4
        d[key] /= 3
        d[key] %= 5
        Println(key, d[key])
    }
    let x = 3.0
    x *= 2.5
    x /= 2.0
    let s = "tea"
    s += " time"
    Println(total, adjusted(10), x, s)
}
`)
	var out bytes.Buffer
	if err := Run(entry, &out); err != nil || out.String() != "a 2\nb 0\n1 8 3.75 tea time\n" {
		t.Fatalf("run=%v, got %q", err, out.String())
	}
}

func TestCompoundIndexedTargetResolvedOnceAndReadBeforeRHS(t *testing.T) {
	entry := source(t, t.TempDir(), "main.nutria", `pkg main
fun receiver(refs) {
    Println("receiver")
    ret refs["current"]
}
fun index() {
    Println("key")
    ret "x"
}
fun delta(original, refs) {
    Println("right")
    original["x"] = 100
    refs["current"] = {"x": 900}
    ret 2
}
fun Main() {
    let original = {"x": 10}
    let refs = {"current": original}
    receiver(refs)[index()] += delta(original, refs)
    Println(original["x"], refs["current"]["x"])
}
`)
	var out bytes.Buffer
	if err := Run(entry, &out); err != nil || out.String() != "receiver\nkey\nright\n12 900\n" {
		t.Fatalf("run=%v, got %q", err, out.String())
	}
}

func TestCompoundDiagnostics(t *testing.T) {
	for _, tc := range []struct {
		name, statement, want, output string
		column                        int
	}{
		{"missing key blocks RHS", `d["missing"] += rhs()`, "missing dictionary key", "start\n", 18},
		{"invalid list index blocks RHS", `xs[1] += rhs()`, "list index 1 out of bounds", "start\n", 11},
		{"bad key blocks RHS", `d[1.5] += rhs()`, "dictionary keys", "start\n", 12},
		{"undeclared local fails before running", "oops += rhs()", "undeclared local", "", 5},
		{"discard fails before running", "_ += rhs()", "discard _", "", 5},
		{"expression cannot be a target", "(1 + 2) += rhs()", "compound assignment target", "", 13},
		{"no expression assignment", "Println(n += 1)", "+=", "", 15},
		{"overflow", "big += rhs()", "integer overflow", "start\nright\n", 9},
		{"division by zero", "n /= 0", "division by zero", "start\n", 7},
		{"no implicit conversion", "n += 1.0", "not defined for integer and float", "start\n", 7},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := "pkg main\nfun rhs() { Println(\"right\"); ret 1 }\nfun Main() {\n    let d = {}\n    let xs = [0]\n    let n = 1\n    let big = 9223372036854775807\n    Println(\"start\")\n    " + tc.statement + "\n}\n"
			entry := source(t, t.TempDir(), "main.nutria", body)
			var out bytes.Buffer
			var diag *token.Diagnostic
			err := RunWithSource(entry, &out)
			if !errors.As(err, &diag) || !strings.Contains(diag.Message, tc.want) ||
				diag.At.Line != 9 || diag.At.Column != tc.column || out.String() != tc.output {
				t.Fatalf("run=%v (%+v), got %q, want %q at 9:%d and output %q", err, diag, out.String(), tc.want, tc.column, tc.output)
			}
		})
	}
}

func TestCompoundREPLDoesNotWriteOnError(t *testing.T) {
	var out bytes.Buffer
	repl, err := NewREPL(t.TempDir(), &out)
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{`let n = 10`, `let d = {"x": 22}`, `n += 2`, `d["x"] -= 2`} {
		if err := repl.Eval(line); err != nil {
			t.Fatal(err)
		}
	}
	for _, line := range []string{`n /= 0`, `d["x"] %= 0`} {
		if err := repl.Eval(line); err == nil || !strings.Contains(err.Error(), "division by zero") {
			t.Fatalf("%s: %v", line, err)
		}
	}
	for _, line := range []string{`n`, `d["x"]`} {
		if err := repl.Eval(line); err != nil {
			t.Fatal(err)
		}
	}
	if out.String() != "12\n20\n" {
		t.Fatalf("got %q", out.String())
	}
}

func TestCompoundEditorUsesLiveLocalBinding(t *testing.T) {
	entry := source(t, t.TempDir(), "main.nutria", "pkg main\nfun Main() {}\n")
	dir, err := filepath.EvalSymlinks(filepath.Dir(entry))
	if err != nil {
		t.Fatal(err)
	}
	entry = filepath.Join(dir, filepath.Base(entry))
	src := "pkg main\nfun Main() {\n    let total = 0\n    total += 1\n}\n"
	overlay := map[string]string{entry: src}
	if diags := Check(entry, overlay).Diagnostics; len(diags) != 0 {
		t.Fatalf("unexpected diagnostics: %v", diags)
	}
	def := FindDefinition(entry, overlay, entry, token.Point{Line: 4, Column: 6})
	if def == nil || def.Range != (token.Span{3, 9, 3, 14}) {
		t.Fatalf("wanted the let binding, got %+v", def)
	}
	overlay[entry] = strings.Replace(src, "total +=", "typo +=", 1)
	diags := Check(entry, overlay).Diagnostics
	if len(diags) != 1 || diags[0].Code != token.UndefinedName || diags[0].At.Line != 4 {
		t.Fatalf("wanted an undefined name at the compound target, got %v", diags)
	}
}
