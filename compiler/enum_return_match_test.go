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

func TestEnumReturnMatchProof(t *testing.T) {
	const decls = `pkg main
enum Ordering { Less, Greater, Equal }
enum Other { Equal }
fun compare(x: Int, y: Int) Ordering {
    if x > y { return Ordering.Greater } elseif x < y { return Ordering.Less }
    return Ordering.Equal
}
fun dynamic(x, y) { return compare(x, y) }
fun bad(x) Ordering { return x }
`
	const cases = ` {
        case Ordering.Less { Println("less") }
        case Ordering.Greater { Println("greater") }
        case Ordering.Equal { Println("same") }
    }`
	const missing = ` { case Ordering.Less {} }`
	const incompatible = ` { case Other.Equal {} else {} }`
	for _, tc := range []struct {
		name, body, want, code, message string
	}{
		{"direct", "match compare(14,14)" + cases, "same\n", "", ""},
		{"direct less", "match compare(3,4)" + cases, "less\n", "", ""},
		{"direct greater", "match compare(4,3)" + cases, "greater\n", "", ""},
		{"local", "let order = compare(14,14)\nmatch order" + cases, "same\n", "", ""},
		{"initializer before shadowing", "let compare = compare(14,14)\nmatch compare" + cases, "same\n", "", ""},
		{"local inside loop", "for i := 1..2 { let order = compare(i,i)\nmatch order" + cases + "\norder = 0\n}", "same\nsame\n", "", ""},
		{"missing direct", "match compare(14,14)" + missing, "", token.InvalidEnum, "missing Ordering.Greater"},
		{"missing local", "let order = compare(14,14)\nmatch order" + missing, "", token.InvalidEnum, "missing Ordering.Greater"},
		{"wrong enum direct", "match compare(14,14)" + incompatible, "", token.InvalidMatch, "cannot match"},
		{"wrong enum local", "let order = compare(14,14)\nmatch order" + incompatible, "", token.InvalidMatch, "cannot match"},
		{"dynamic function", "match dynamic(14,14)" + cases, "", token.InvalidEnum, "requires else"},
		{"indirect function", "let call = compare\nmatch call(14,14)" + cases, "", token.InvalidEnum, "requires else"},
		{"shadowed function", "let compare = fun(x, y) { return 0 }\nmatch compare(14,14)" + cases, "", token.InvalidEnum, "requires else"},
		{"bare variant local", "let order = Ordering.Equal\nmatch order" + cases, "", token.InvalidEnum, "requires else"},
		{"reassigned local", "let order = compare(14,14)\norder = false\nmatch order" + cases, "", token.InvalidEnum, "requires else"},
		{"conditional reassignment", "let order = compare(14,14)\nif false { order = 0 }\nmatch order" + cases, "", token.InvalidEnum, "requires else"},
		{"loop backedge", "let order = compare(14,14)\nfor i := 1..2 { match order" + cases + "\norder = 0\n}", "", token.InvalidEnum, "requires else"},
		{"loop condition scope", "let order = compare(14,14)\nfor false { order = 0 }\nmatch order" + cases, "", token.InvalidEnum, "requires else"},
		{"scope exit", "if true { let order = compare(14,14) }\nlet order = 0\nmatch order" + cases, "", token.InvalidEnum, "requires else"},
		{"wrong runtime return", "match bad(dynamic(0,0) == Ordering.Equal)" + cases, "", token.ReturnContractMismatch, "expects Ordering"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := source(t, t.TempDir(), "main.nutria", decls+"fun Main() {\n"+tc.body+"\n}\n")
			diags := Check(path, nil).Diagnostics
			// bad has an uncontracted parameter, so its wrong return is
			// intentionally only established at execution.
			if tc.code == "" || tc.name == "wrong runtime return" {
				if len(diags) != 0 {
					t.Fatalf("check: %v", diags)
				}
			} else if len(diags) == 0 || diags[0].Code != tc.code || !strings.Contains(diags[0].Message, tc.message) {
				t.Fatalf("check: %v; want %s %s", diags, tc.code, tc.message)
			}
			var out bytes.Buffer
			err := Run(path, &out)
			if tc.code == "" {
				if err != nil || out.String() != tc.want {
					t.Fatalf("run: %q %v; want %q", out.String(), err, tc.want)
				}
			} else {
				var d *token.Diagnostic
				if !errors.As(err, &d) || d.Code != tc.code || !strings.Contains(d.Message, tc.message) || out.Len() != 0 {
					t.Fatalf("run: %q %v; want %s %s", out.String(), err, tc.code, tc.message)
				}
			}
		})
	}
}

func TestImportedEnumReturnMatchProof(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "order"), 0700); err != nil {
		t.Fatal(err)
	}
	source(t, root, "order/order.nutria", `pkg order
enum Ordering { Less, Greater, Equal }
fun Compare(x: Int, y: Int) Ordering { return Ordering.Equal }
`)
	for _, subject := range []string{"order.Compare(14,14)", "local"} {
		t.Run(subject, func(t *testing.T) {
			prefix := ""
			if subject == "local" {
				prefix = "let local = order.Compare(14,14)\n"
			}
			entry := source(t, root, "main.nutria", `pkg main
import order
fun Main() {
`+prefix+"match "+subject+` {
    case order.Ordering.Less {}
    case order.Ordering.Greater {}
    case order.Ordering.Equal { Println("same") }
}
}
`)
			if d := Check(entry, nil).Diagnostics; len(d) != 0 {
				t.Fatalf("check: %v", d)
			}
			var out bytes.Buffer
			if err := Run(entry, &out); err != nil || out.String() != "same\n" {
				t.Fatalf("run: %q %v", out.String(), err)
			}
		})
	}
}
