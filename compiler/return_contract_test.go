package compiler

import (
	"bytes"
	"errors"
	"io"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nutria-lang/nutriac/token"
)

func TestReturnContractsSuccess(t *testing.T) {
	root := t.TempDir()
	source(t, root, "geometry/main.nutria", `pkg geometry
rec Point { x: Int, y: Int }
Point::Sum(self) Int { ret self.x + self.y }
fun Origin() Tuple { ret (0, 0) }
`)
	entry := source(t, root, "main.nutria", `pkg main
import (geometry, strconv, collections/set)
fun Parse(input: String) Result { ret strconv.TryParseInt(input) }
fun Both(input: Bool) Bool { ret input }
fun ListValue() List { ret [null, 1] }
fun DictValue() Dict { ret {"a": 1} }
fun SetValue() Set { ret set.New() }
fun FloatValue() Float { ret 0.5 }
fun StringValue() String { ret "hello" }
fun Bare() { ret }
fun Fallthrough() {}
fun Main() {
    let p = geometry.Point {x: 3, y: 4}
    let call = geometry.Origin
    let (x, y) = call()
    Println(p.Sum(), x, y)
    for s := ["42", "oops"] {
        match Parse(s) {
            ok(age) { Println(age) }
            err(code, _) { Println("parse error") }
        }
    }
    Println(Both(true), Len(ListValue()), Len(DictValue()), Len(SetValue()))
    Println(FloatValue(), StringValue(), Bare(), Fallthrough())
}
`)
	if got := Check(entry, nil).Diagnostics; len(got) != 0 {
		t.Fatalf("--check: %v", got)
	}
	var out bytes.Buffer
	const want = "7 0 0\n42\nparse error\ntrue 2 1 0\n0.5 hello null null\n"
	if err := Run(entry, &out); err != nil || out.String() != want {
		t.Fatalf("got %q, %v; want %q", out.String(), err, want)
	}
}

func TestReturnContractErrors(t *testing.T) {
	for _, tt := range []struct {
		name, call, declaration, marker, message string
		line                                     int
	}{
		{"wrong type", "Value()", "fun Value() Int {\n    ret 3.0\n}", "ret", "Value: return contract expects Int, got Float", 4},
		{"Dict is not Set", "Value()", "fun Value() Set {\n    ret {}\n}", "ret", "expects Set, got Dict", 4},
		{"null is a value", "Value()", "fun Value() Int {\n    ret null\n}", "ret", "expects Int, got null", 4},
		{"no implicit Result", "Value()", "fun Value() Result {\n    ret 1\n}", "ret", "expects Result, got Int", 4},
		{"bare ret", "Value()", "fun Value() Int {\n    ret\n}", "ret", "expects Int, no value returned", 4},
		{"fallthrough after nested block", "Value()", "fun Value() Int {\n    if false { ret 1 }\n}", "}", "expects Int, no value returned", 5},
		{"method", "let p = Point {x: 1}; p.Value()", "rec Point {x}\nPoint::Value(self) Bool {\n    ret self.x\n}", "ret", "Point::Value: return contract expects Bool, got Int", 5},
		{"method fallthrough", "let p = Point {x: 1}; p.Value()", "rec Point {x}\nPoint::Value(self) Bool {\n    if false { ret true }\n}", "}", "Point::Value: return contract expects Bool, no value returned", 6},
		{"match uses regular frame", "Value()", "fun Value() Int {\n    match 0 {\n        case 0 { ret false }\n        else { ret 1 }\n    }\n}", "ret", "expects Int, got Bool", 5},
	} {
		t.Run(tt.name, func(t *testing.T) {
			entry := source(t, t.TempDir(), "main.nutria", "pkg main\nfun Main() { "+tt.call+" }\n"+tt.declaration+"\n")
			// The unannotated record field remains dynamic; all the
			// other cases have a provable wrong kind or no value.
			got := Check(entry, nil).Diagnostics
			if tt.name == "method" {
				if len(got) != 0 {
					t.Fatalf("unexpected static errors: %v", got)
				}
			} else if len(got) != 1 || got[0].Code != token.ReturnContractMismatch ||
				got[0].At.Line != tt.line || got[0].Range != token.WordSpan(got[0].At, tt.marker) ||
				!strings.Contains(got[0].Message, tt.message) {
				t.Fatalf("static errors = %v, want %q at line %d", got, tt.message, tt.line)
			}
			var d *token.Diagnostic
			err := RunWithOptions(entry, io.Discard, RunOptions{IncludeSource: true})
			if !errors.As(err, &d) || d.Code != token.ReturnContractMismatch || d.At.Line != tt.line ||
				!strings.Contains(d.Message, tt.message) || d.Range != token.WordSpan(d.At, tt.marker) ||
				d.At.Column != strings.Index(d.SourceLine, tt.marker)+1 {
				t.Fatalf("got %+v; want %s on line %d at %q", d, tt.message, tt.line, tt.marker)
			}
		})
	}
}

func TestReturnContractDeclarationValidation(t *testing.T) {
	for _, tt := range []struct{ code, message string }{
		{"fun Value() Integer { ret 1 }", "unknown return contract Integer"},
		{"fun Value() int { ret 1 }", "unknown return contract int"},
		{"fun Value() null { ret null }", "expected {"},
		{"fun Value(): Int { ret 1 }", "expected {"},
		{"fun Value(v: Result) {}", "unknown parameter contract Result"},
		{"fun Value() { let f = fun() Int { ret 1 } }", "anonymous functions cannot declare a return contract"},
		{"fun Value() Int { ret fun() {} }", "cannot return a closure"},
	} {
		t.Run(tt.message, func(t *testing.T) {
			entry := source(t, t.TempDir(), "main.nutria", "pkg main\nfun Main() {}\n"+tt.code+"\n")
			got := Check(entry, nil).Diagnostics
			if len(got) == 0 || !strings.Contains(got[0].Error(), tt.message) {
				t.Fatalf("--check = %v; want %q", got, tt.message)
			}
		})
	}
}

func TestReturnContractImportedErrorAndSingleEvaluation(t *testing.T) {
	root := t.TempDir()
	callee := source(t, root, "helper/main.nutria", `pkg helper
fun Value() Float {
    ret SideEffect()
}
fun SideEffect() { Println("once"); ret 1 }
`)
	callee, resolveErr := filepath.EvalSymlinks(callee)
	if resolveErr != nil {
		t.Fatal(resolveErr)
	}
	entry := source(t, root, "main.nutria", "pkg main\nimport helper\nfun Main() { Println(helper.Value()) }\n")
	var out bytes.Buffer
	var d *token.Diagnostic
	err := Run(entry, &out)
	if !errors.As(err, &d) || d.At.File != callee || d.At.Line != 3 || d.Code != token.ReturnContractMismatch || out.String() != "once\n" {
		t.Fatalf("diagnostic %v, output %q", err, out.String())
	}
}
