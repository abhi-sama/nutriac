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

func TestRecordContractsRuntimeAcrossPackages(t *testing.T) {
	root := t.TempDir()
	for _, dir := range []string{"geometry", "other"} {
		if err := os.Mkdir(filepath.Join(root, dir), 0700); err != nil {
			t.Fatal(err)
		}
		source(t, root, dir+"/types.nutria", `pkg geometry
rec Point { x: Int }
rec privatePoint { x: Int }
`)
	}
	entry := source(t, root, "main.nutria", `pkg main
import (geometry as geo, geometry as second)
rec Shape { center: geo.Point }
rec Tree { children: List }
fun Make(p: second.Point) Shape { ret Shape { center: p } }
Shape::Center(self) geo.Point { ret self.center }
fun Main() {
    let shape = Make(geo.Point { x: 42 })
    let tree = Tree { children: [] }
    Println(shape.Center().x, Len(tree.children))
}
`)
	var out bytes.Buffer
	if err := Run(entry, &out); err != nil || out.String() != "42 0\n" {
		t.Fatalf("run = %q, %v; want 42 0", out.String(), err)
	}
	entry = source(t, root, "main.nutria", `pkg main
import (geometry as geo, other)
fun Want(p: geo.Point) {}
fun Main() { Want(other.Point { x: 1 }) }
`)
	var d *token.Diagnostic
	if err := RunWithSource(entry, &out); !errors.As(err, &d) || d.Code != token.ContractMismatch ||
		!strings.Contains(d.Message, "expects geo.Point, got geometry.Point") {
		t.Fatalf("run = %v; same package/type name at different import paths must not match", err)
	}
	entry = source(t, root, "main.nutria", `pkg main
import geometry as geo
fun Hidden(p: geo.privatePoint) {}
fun Main() {}
`)
	if err := Run(entry, &out); err == nil || !strings.Contains(err.Error(), "unknown parameter contract geo.privatePoint") {
		t.Fatalf("run = %v; unexported record must not be available as a contract", err)
	}
}

func TestRecordContractsRuntimeDiagnostics(t *testing.T) {
	const types = `pkg main
rec Point { x: Int }
rec Size { x: Int }
rec Shape { center: Point }
fun Want(p: Point) {}
fun Return(x) Point { ret x }
`
	for _, tc := range []struct{ name, body, code, message string }{
		{"argument", "Want(Size { x: 1 })", token.ContractMismatch, "expects Point, got main.Size"},
		{"field", "let _ = Shape { center: Size { x: 1 } }", token.ContractMismatch, "Shape.center expects Point, got main.Size"},
		{"update", "let s = Shape { center: Point { x: 0 } }; let _ = Shape { ...s, center: Size { x: 1 } }", token.ContractMismatch, "Shape.center expects Point, got main.Size"},
		{"return", "let _ = Return(Size { x: 1 })", token.ReturnContractMismatch, "return contract expects Point, got main.Size"},
		{"null", "let _ = Return(null)", token.ReturnContractMismatch, "return contract expects Point, got null"},
		{"dictionary", `Want({"x": 1})`, token.ContractMismatch, "expects Point, got Dict"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			entry := source(t, t.TempDir(), "main.nutria", types+"fun Main() { "+tc.body+" }\n")
			var out bytes.Buffer
			var d *token.Diagnostic
			if err := RunWithSource(entry, &out); !errors.As(err, &d) || d.Code != tc.code || !strings.Contains(d.Message, tc.message) || !d.Range.Valid() {
				t.Fatalf("run = %q, %#v, %v; want %s %s with a source span", out.String(), d, err, tc.code, tc.message)
			}
		})
	}
}

func TestRequiredRecordContractCycles(t *testing.T) {
	for _, tc := range []struct {
		name, decls, other, want string
	}{
		{"self", "rec Node { next: Node }", "", "Node.next requires Node"},
		{"mutual", "rec A { next: B }\nrec B { next: A }", "", "B.next requires A"},
		{"forward across files", "rec A { next: B }", "rec B { next: A }", "B.next requires A"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			entry := source(t, root, "main.nutria", "pkg main\n"+tc.decls+"\nfun Main() {}\n")
			if tc.other != "" {
				source(t, root, "types.nutria", "pkg main\n"+tc.other+"\n")
			}
			diagnostics := Check(entry, nil).Diagnostics
			if len(diagnostics) != 1 || diagnostics[0].Code != token.ContractMismatch ||
				!strings.Contains(diagnostics[0].Message, "required record-field cycle: "+tc.want) || !diagnostics[0].Range.Valid() {
				t.Fatalf("check = %v; want required record-field cycle: %s", diagnostics, tc.want)
			}
			var out bytes.Buffer
			if err := Run(entry, &out); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("run = %v; want required record-field cycle: %s", err, tc.want)
			}
		})
	}
}

func TestRecordContractDefinitionAndHover(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	entry := source(t, root, "main.nutria", `pkg main
rec Point { x: Int }
fun Keep(p: Point) Point { ret p }
fun Main() { let _ = Keep(Point { x: 0 }) }
`)
	for _, col := range []int32{13, 20} {
		target := FindDefinition(entry, nil, entry, token.Point{Line: 3, Column: col})
		if target == nil || target.Range != (token.Span{2, 5, 2, 10}) {
			t.Fatalf("definition at column %d = %+v; want Point declaration", col, target)
		}
	}
	hover := FindFunctionHover(entry, nil, entry, token.Point{Line: 4, Column: 23})
	if hover == nil || hover.Signature != "fun Keep(p: Point) Point" {
		t.Fatalf("hover = %+v; want record contract signature", hover)
	}
}
