package compiler

import (
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/nutria-lang/nutriac/token"
)

func TestCheckKnownRecordMembers(t *testing.T) {
	root := t.TempDir()
	source(t, root, "geom/point.nutria", "pkg geom\nrec Point { x }\nPoint::Sum(self) { ret self.x }")
	p := source(t, root, "main.nutria", `pkg main
import geom as g
fun Main() {
    let p = g.Point { x: 1 }
    Println(p.xx)
    Println((g.Point { x: 2 }).xx)
    Println(p.Smu())
    Println(p.x, p.Sum())
    for i := 0..<3 { Println(p.xx, i) }
}
`)
	d := Check(p, nil).Diagnostics
	if len(d) != 4 {
		t.Fatalf("want four member errors, got %v", d)
	}
	for i, line := range []int32{5, 6, 7, 9} {
		want := "xx"
		if i == 2 {
			want = "Smu"
		}
		if d[i].Code != token.UnknownRecordMember || d[i].Range[0] != line ||
			d[i].Range[3]-d[i].Range[1] != int32(len(want)) ||
			!strings.HasSuffix(d[i].Message, "Point has no field or method "+want) {
			t.Fatalf("unexpected diagnostic: %+v", d[i])
		}
	}
}

func TestCheckRecordMemberDoesNotGuessRuntimeShape(t *testing.T) {
	for _, tc := range []struct{ name, body string }{
		{"after assignment", "let p = A { x: 1 }; p = B { y: 2 }; Println(p.y)"},
		{"branch assignment", "let p = A { x: 1 }; if true { p = B { y: 2 } }; Println(p.y)"},
		{"loop backedge", "let p = A { x: 1 }; for i := 0..<2 { if i == 1 { Println(p.y) }; p = B { y: 2 } }"},
		{"conditional loop backedge", "let p = A { x: 1 }; for p.x < 2 { p = A { x: 2 } }"},
		{"alias and returned record", "let p = A { x: 1 }; let alias = p; Println(alias.y); Println(Make().x)"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := source(t, t.TempDir(), "main.nutria", "pkg main\nrec A { x }\nrec B { y }\nfun Make() { ret A { x: 1 } }\nfun Main() { "+tc.body+" }")
			if d := Check(p, nil).Diagnostics; len(d) != 0 {
				t.Fatalf("uncertain receiver produced %v", d)
			}
		})
	}
}

func TestCheckRecordMemberBeforeReassignment(t *testing.T) {
	p := source(t, t.TempDir(), "main.nutria", `pkg main
rec A { x }
rec B { y }
fun Main() {
    let p = A { x: 1 }
    Println(p.y)
    p = B { y: 2 }
    Println(p.y)
    let wrong = (A { missing: 1 }).alsoMissing
}
`)
	d := Check(p, nil).Diagnostics
	var memberLines []int32
	for _, e := range d {
		if e.Code == token.UnknownRecordMember {
			memberLines = append(memberLines, e.Range[0])
		}
	}
	// Only p.y before reassignment and the bad literal field are errors.
	// The invalid literal must not cause a second member error at alsoMissing.
	if len(memberLines) != 2 || memberLines[0] != 6 || memberLines[1] != 9 {
		t.Fatalf("wrong member locations or cascading error: %v", d)
	}
}

func TestUnknownRecordMemberDiagnosticMatchesRuntime(t *testing.T) {
	p := source(t, t.TempDir(), "main.nutria", `pkg main
rec Point { x }
fun Main() {
    let p = Point { x: 3 }
    p.Smu()
}
`)
	got := Check(p, nil).Diagnostics
	var d *token.Diagnostic
	if err := Run(p, io.Discard); !errors.As(err, &d) || d.Code != token.UnknownRecordMember ||
		len(got) != 1 || d.Range != (token.Span{5, 7, 5, 10}) ||
		d.Range != got[0].Range || d.Message != got[0].Message {
		t.Fatalf("check %v; run %+v", got, err)
	}
}
