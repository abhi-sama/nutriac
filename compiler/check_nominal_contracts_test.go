package compiler

import (
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/nutria-lang/nutriac/token"
)

const nominalContractTypes = `pkg main
rec Point { x: Int }
rec Size { x: Int }
rec Segment { start: Point }
enum Phase { One }
enum Other { One }
fun Need(p: Point) {}
fun NeedPhase(p: Phase) {}
fun Origin() Point { ret Point { x: 3 } }
fun Unknown(x) { ret x }
Point::Join(self, other: Point) Segment { ret Segment { start: other } }
`

func TestCheckNominalContractMismatches(t *testing.T) {
	for _, tc := range []struct{ body, code, detail string }{
		{"fun Bad() Point { ret Size { x: 1 } }", token.ReturnContractMismatch, "expects Point, got main.Size"},
		{"fun Bad(p: Other) Phase { ret p }", token.ReturnContractMismatch, "expects Phase, got main.Other"},
		{"fun Bad(n: Int) Point { ret n }", token.ReturnContractMismatch, "expects Point, got Int"},
		{"fun Bad() Phase { ret Origin().x }", token.ReturnContractMismatch, "expects Phase, got Int"},
		{"fun Number() Int { ret 1 }\nfun Bad() { Need(Number()) }", token.ContractMismatch, "expects Point, got Int"},
		{"fun Bad() { Need(Size { x: 1 }) }", token.ContractMismatch, "parameter p expects Point, got main.Size"},
		{"fun Bad() { NeedPhase(Origin()) }", token.ContractMismatch, "expects Phase, got main.Point"},
		{"fun Bad() { Origin().Join(Size { x: 0 }) }", token.ContractMismatch, "parameter other expects Point, got main.Size"},
		{"fun Bad() { let _ = Segment { start: Size { x: 1 } } }", token.ContractMismatch, "Segment.start expects Point, got main.Size"},
		{"fun Bad(s: Segment) { let _ = Segment { ...s, start: Size { x: 1 } } }", token.ContractMismatch, "Segment.start expects Point, got main.Size"},
		{"fun Bad(p: Point) { Println(p.xx) }", token.UnknownRecordMember, "has no field or method xx"},
		{"fun Bad() { Println(Origin().xx) }", token.UnknownRecordMember, "has no field or method xx"},
		{"fun Bad(s: Segment) { Println(s.start.xx) }", token.UnknownRecordMember, "has no field or method xx"},
		{"fun Bad() { let f = fun(p: Point) { Println(p.xx) } }", token.UnknownRecordMember, "has no field or method xx"},
	} {
		t.Run(tc.body, func(t *testing.T) {
			path := source(t, t.TempDir(), "main.nutria", nominalContractTypes+tc.body+"\nfun Main() {}\n")
			diags := Check(path, nil).Diagnostics
			if len(diags) != 1 || diags[0].Code != tc.code || !diags[0].Range.Valid() || !strings.Contains(diags[0].Message, tc.detail) {
				t.Fatalf("got %v; want one %s diagnostic containing %q", diags, tc.code, tc.detail)
			}
		})
	}
}

func TestCheckNominalFactsStayConservative(t *testing.T) {
	path := source(t, t.TempDir(), "main.nutria", nominalContractTypes+`
fun Local(p: Point, change) {
    p = Size { x: 2 }
    Println(p.extra)
    Need(p)
}
fun Conditional(p: Point, change) {
    if change { p = Unknown(0) }
    Need(p)
    Println(p.extra)
}
fun Loop(p: Point) {
    for i := 0..<3 {
        if i > 0 { Println(p.extra) }
        p = Unknown(0)
    }
}
fun Main() {
    Need(Unknown(Size { x: 2 }))
}
`)
	if d := Check(path, nil).Diagnostics; len(d) != 0 {
		t.Fatalf("check guessed a type: %v", d)
	}
	var d *token.Diagnostic
	if err := RunWithSource(path, io.Discard); !errors.As(err, &d) || d.Code != token.ContractMismatch {
		t.Fatalf("runtime should reject unknown input: %v", err)
	}
}

func TestCheckNominalProofDoesNotChangeEnumExhaustiveness(t *testing.T) {
	path := source(t, t.TempDir(), "main.nutria", nominalContractTypes+`
fun Main() {
    let p = Phase.One
    match p {
        case Phase.One {}
    }
}
`)
	diags := Check(path, nil).Diagnostics
	if len(diags) != 1 || diags[0].Code != token.InvalidEnum || !strings.Contains(diags[0].Message, "requires else") {
		t.Fatalf("got %v; unannotated binding still requires else", diags)
	}
}

func TestCheckNominalNestedCalls(t *testing.T) {
	// Cross both the small node buffer and the first map bucket. Even an
	// unannotated outer call must still check contracts inside its arguments.
	expr := "Origin()" + strings.Repeat(".Join(Origin()).start", 12)
	path := source(t, t.TempDir(), "main.nutria", nominalContractTypes+"fun Main() { Unknown(NeedPhase("+expr+")) }\n")
	d := Check(path, nil).Diagnostics
	if len(d) != 1 || d[0].Code != token.ContractMismatch || !strings.Contains(d[0].Message, "expects Phase, got main.Point") {
		t.Fatalf("unexpected diagnostics: %v", d)
	}
}
