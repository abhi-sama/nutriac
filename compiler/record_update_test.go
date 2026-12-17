package compiler

import (
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/nutria-lang/nutriac/token"
)

func TestRecordUpdateOrderSharingAndImportedType(t *testing.T) {
	entry := recordProject(t, map[string]string{
		"geometry/point.nutria": `pkg geometry
rec Point { x: Int, y: Int, items: List }
Point::WithX(self, x: Int) { ret Point { ...self, x: x } }
`,
		"main.nutria": `pkg main
import geometry as g
import collections/list
fun Base(p) { Println("base"); ret p }
fun Value(n) { Println(n); ret n }
fun Main() {
    let p = g.Point { x: 3, y: 4, items: [1, 2] }
    let q = g.Point { ...Base(p), y: Value(8), x: Value(7) }
    list.Append(q.items, 3)
    Println(p.x, p.y, q.x, q.y, Len(p.items), q.WithX(10).x)
    if (g.Point { ...p, x: 9 }).x == 9 { Println("header") }
}
`})
	if d := Check(entry, nil).Diagnostics; len(d) != 0 {
		t.Fatalf("check: %v", d)
	}
	var out bytes.Buffer
	if err := Run(entry, &out); err != nil || out.String() != "base\n8\n7\n3 4 7 8 3 10\nheader\n" {
		t.Fatalf("output %q, error %v", &out, err)
	}
}

func TestRecordUpdateChecksBaseBeforeOverrides(t *testing.T) {
	entry := recordProject(t, map[string]string{"main.nutria": `pkg main
rec A { x }
rec B { x }
fun Base() { Println("base"); ret B { x: 1 } }
fun Override() { Println("override"); ret 12 }
fun Main() { Println(A { ...Base(), x: Override() }) }
`})
	if d := Check(entry, nil).Diagnostics; len(d) != 0 {
		t.Fatalf("checker guessed a return type: %v", d)
	}
	var out bytes.Buffer
	var d *token.Diagnostic
	if err := Run(entry, &out); !errors.As(err, &d) || d.Code != token.RecordUpdateBase || out.String() != "base\n" ||
		d.Range != (token.Span{6, 26, 6, 29}) {
		t.Fatalf("output %q, diagnostic %+v", &out, err)
	}
}

func TestRecordUpdateDiagnostics(t *testing.T) {
	for _, tc := range []struct {
		name, expression, want string
	}{
		{"different literal", "A { ...B { x: 1 }, x: 2 }", "main.B"},
		{"known local", "A { ...p, x: 2 }", "main.B"},
		{"scalar literal", "A { ...false, x: 2 }", "Bool"},
		{"unknown override", "A { ...A { x: 1 }, z: 2 }", "has no field z"},
		{"duplicate override", "A { ...A { x: 1 }, x: 2, x: 3 }", "duplicate field A.x"},
		{"base last", "A { x: 2, ...p }", "before the field overrides"},
		{"multiple bases", "A { ...p, ...p, x: 2 }", "before the field overrides"},
		{"no overrides", "A { ...p, }", "at least one field override"},
		{"bare spread", "...p", "expected an expression"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			entry := source(t, t.TempDir(), "main.nutria", "pkg main\nrec A { x }\nrec B { x }\nfun Main() { let p = B { x: 1 }; Println("+tc.expression+") }\n")
			d := Check(entry, nil).Diagnostics
			if len(d) != 1 || !strings.Contains(d[0].Message, tc.want) {
				t.Fatalf("check: %v", d)
			}
			if err := Run(entry, io.Discard); err == nil {
				t.Fatal("runtime accepted invalid update")
			}
		})
	}
}

func TestRecordUpdateContractsAndReassignment(t *testing.T) {
	for _, tc := range []struct{ name, expr, wantCode string }{
		{"valid after reassignment", "let b = Other { x: 1 }; b = Point { x: 1, y: 2 }; Println(Point { ...b, x: 3 }.y)", ""},
		{"override contract", "let b = Point { x: 1, y: 2 }; Println(Point { ...b, x: false }.y)", token.ContractMismatch},
	} {
		t.Run(tc.name, func(t *testing.T) {
			entry := source(t, t.TempDir(), "main.nutria", "pkg main\nrec Point { x: Int, y: Int }\nrec Other { x }\nfun Main() { "+tc.expr+" }\n")
			if d := Check(entry, nil).Diagnostics; len(d) != 0 {
				t.Fatalf("check: %v", d)
			}
			var out bytes.Buffer
			err := Run(entry, &out)
			if tc.wantCode == "" {
				if err != nil || out.String() != "2\n" {
					t.Fatalf("output %q, error %v", &out, err)
				}
				return
			}
			var d *token.Diagnostic
			if !errors.As(err, &d) || d.Code != tc.wantCode {
				t.Fatalf("error: %v", err)
			}
		})
	}
}
