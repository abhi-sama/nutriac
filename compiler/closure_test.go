package compiler

import (
	"bytes"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nutria-lang/nutriac/token"
)

func TestClosureScalarSnapshotsAndCallbacks(t *testing.T) {
	const program = `pkg main
import collections/list
fun Apply(callback, x) { ret callback(x) }
fun Main() {
    let rows = [{"name":"A","price":2,"quantity":1},{"name":"B","price":1,"quantity":2},{"name":"C","price":2,"quantity":0}]
    let field = "price"
    let less = fun(a: Dict, b: Dict) { ret a[field] < b[field] }
    field = "quantity"
    let byPrice = list.Sorted(rows, less)
    let byQuantity = list.Sorted(rows, fun(a,b) { ret a[field] < b[field] })
    Println(byPrice[0]["name"], byPrice[1]["name"], byPrice[2]["name"])
    Println(byQuantity[0]["name"], rows[0]["name"])
    let n = 4
    let add = fun(x: Int) {
        let y = n + x
        y += 1
        ret y
    }
    n = 100
    Println(Apply(add, 2), add(0), fun() { ret n }())
    let unused = {"irrelevant":0}
    let nested = fun(x) {
        let inner = fun() { ret x + n }
        ret inner()
    }
    n = 1000
    Println(nested(3))
    let empty = null
    let before = fun() { ret empty }
    empty = true
    Println(before())
}
`
	entry := source(t, t.TempDir(), "main.nutria", program)
	var out bytes.Buffer
	if err := Run(entry, &out); err != nil {
		t.Fatal(err)
	}
	if want := "B A C\nC A\n7 5 100\n103\nnull\n"; out.String() != want {
		t.Fatalf("output = %q, want %q", out.String(), want)
	}
}

func TestClosureDiagnostics(t *testing.T) {
	for _, tc := range []struct {
		name, body, code, message string
		static                    bool
	}{
		{"read-only simple", `let x = 1; let c = fun() { x = 2 }`, token.InvalidCapture, "captured name", true},
		{"read-only compound", `let x = 1; let c = fun() { x += 2 }`, token.InvalidCapture, "captured name", true},
		{"inside branch", `let x = 1; let c = fun() { if false { x = 2 } }`, token.InvalidCapture, "read-only", true},
		{"undefined", `let c = fun() { ret later }; let later = 1`, token.UndefinedName, "undefined name later", true},
		{"recursive self", `let c = fun() { ret c() }`, token.UndefinedName, "undefined name c", true},
		{"shadowing", `let x = 1; let c = fun(x) { ret x }`, "", "would shadow", true},
		{"duplicate parameter", `let c = fun(x,x) {}`, "", "duplicate parameter", true},
		{"outer loop", `for i := 1..2 { let c = fun() { break } }`, "", "must be inside a loop", true},
		{"dictionary capture", `let d = {"x":42}; let c = fun() { ret d["x"] }`, token.InvalidClosure, "cannot capture dictionary", false},
		{"list capture", `let xs = [1]; let c = fun() { ret Len(xs) }`, token.InvalidClosure, "cannot capture list", false},
		{"function capture", `let f = fun() { ret 1 }; let c = fun() { ret f() }`, token.InvalidClosure, "cannot capture function", false},
		{"returned value", `let f = fun() {}; ret f`, token.InvalidClosure, "cannot return a closure", true},
		{"return from callback", `let f = fun() { ret fun() {} }; f()`, token.InvalidClosure, "cannot return a closure", true},
		{"list literal", `let f = fun() {}; let xs = [f]`, token.InvalidClosure, "cannot store a closure", false},
		{"dict literal", `let d = {"f": fun() {}}`, token.InvalidClosure, "cannot store a closure", false},
		{"dict assignment", `let d = {}; d["f"] = fun() {}`, token.InvalidClosure, "cannot store a closure", false},
		{"append", `let xs = []; list.Append(xs, fun() {})`, token.InvalidClosure, "cannot store a closure", false},
		{"contract", `let f = fun(x: Int) {}; f("not an int")`, token.ContractMismatch, "parameter x expects Int", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			entry := source(t, t.TempDir(), "main.nutria", "pkg main\nimport collections/list\nfun Probe() { "+tc.body+" }\nfun Main() { Probe() }\n")
			var d *token.Diagnostic
			if tc.static {
				ds := Check(entry, nil).Diagnostics
				if len(ds) == 0 {
					t.Fatal("no check diagnostic")
				}
				d = ds[0]
			} else {
				err := RunWithSource(entry, &bytes.Buffer{})
				if !errors.As(err, &d) {
					t.Fatalf("no runtime diagnostic: %v", err)
				}
			}
			if !strings.Contains(d.Message, tc.message) || tc.code != "" && d.Code != tc.code || d.At.Line != 3 {
				t.Fatalf("unexpected diagnostic: %+v", d)
			}
		})
	}
}

func TestClosureDefinition(t *testing.T) {
	const program = `pkg main
fun Main() {
    let price = 3
    let compare = fun(x) {
        ret x < price
    }
    Println(compare(2))
}
`
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	entry := source(t, root, "main.nutria", program)
	for _, tc := range []struct {
		word string
		want token.Span
	}{
		{"x", token.Span{4, 23, 4, 24}},
		{"price", token.Span{3, 9, 3, 14}},
	} {
		result := FindDefinition(entry, nil, entry, occurrence(t, program, "ret x < price", tc.word))
		if result == nil || result.Range != tc.want {
			t.Fatalf("%s definition = %+v, want %v", tc.word, result, tc.want)
		}
	}
}

func TestClosureReturnPreflightMatchesRuntime(t *testing.T) {
	for _, tc := range []struct {
		body, marked string
		line         int32
	}{
		{"ret fun(x) { ret x + 1 }", "fun", 3},
		{"let f = fun(x) { ret x + 1 }\nret f", "f", 4},
		{"let f = fun() { ret 1 }\nif true { ret f }", "f", 4},
		{"let outer = fun() { let f = fun() {}; ret f }\nouter()", "f", 3},
	} {
		t.Run(tc.body, func(t *testing.T) {
			code := "pkg main\nfun Probe() {\n" + tc.body + "\n}\nfun Main() { Probe() }"
			path := source(t, t.TempDir(), "main.nutria", code)
			found := Check(path, nil).Diagnostics
			var d *token.Diagnostic
			err := Run(path, &bytes.Buffer{})
			if len(found) != 1 || !errors.As(err, &d) ||
				d.Code != token.InvalidClosure || found[0].Code != d.Code ||
				found[0].Message != d.Message || found[0].Range != d.Range ||
				d.Range[0] != tc.line {
				t.Fatalf("check %v, run %v, want matching closure return diagnostics", found, err)
			}
			line := strings.Split(code, "\n")[d.Range[0]-1]
			if got := line[d.Range[1]-1 : d.Range[3]-1]; got != tc.marked {
				t.Fatalf("marked %q, want %q", got, tc.marked)
			}
		})
	}
}

func TestCheckClosureReturnDoesNotGuessThroughChangesOrAliases(t *testing.T) {
	for _, tc := range []struct {
		name, body   string
		runtimeError bool
	}{
		{"reassigned", "let f = fun() {}; f = 4; ret f", false},
		{"branch write", "let f = fun() {}; if true { f = 4 }; ret f", false},
		{"loop backedge", "let f = fun() {}; for i := 0..<2 { if i == 1 { ret f }; f = 4 }; ret 0", false},
		{"alias", "let f = fun() {}; let alias = f; ret alias", true},
		{"ordinary named function return", "ret Named", false},
		{"callback call", "let f = fun(x) { ret x + 1 }; Println(Apply(f, 2))", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := source(t, t.TempDir(), "main.nutria", "pkg main\nfun Named() {}\nfun Apply(f, x) { ret f(x) }\nfun Probe() { "+tc.body+" }\nfun Main() { Probe() }")
			if found := Check(path, nil).Diagnostics; len(found) != 0 {
				t.Fatalf("unexpected preflight diagnostic: %v", found)
			}
			var out bytes.Buffer
			err := Run(path, &out)
			if !tc.runtimeError {
				if err != nil || tc.name == "callback call" && out.String() != "3\n" {
					t.Fatalf("valid run got output %q and error %v", &out, err)
				}
				return
			}
			var d *token.Diagnostic
			if !errors.As(err, &d) || d.Code != token.InvalidClosure {
				t.Fatalf("wanted runtime closure rejection, got %v", err)
			}
		})
	}
}
