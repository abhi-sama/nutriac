package compiler

import (
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/nutria-lang/nutriac/token"
)

func TestReturnKeywordPreservesExplicitSemantics(t *testing.T) {
	const src = `pkg main
record Point { x: Int }
fun Point::X(self) Int { KEY self.x }
fun Value(n: Int) Int {
    if n == 0 { KEY 5 }
    let f = fun(a) { KEY a + 1 }
    KEY f(n)
}
fun Nothing() { 42 }
fun Bare() { KEY }
fun Main() {
    Println(Value(0), Value(2), Point { x: 8 }.X(), Nothing(), Bare())
    KEY
    Println("unreachable")
}
`
	// Unreachable statement is already statically rejected, so verify both
	// the error and the normal output with it omitted.
	for _, spelling := range []string{"ret", "return"} {
		t.Run(spelling, func(t *testing.T) {
			program := strings.ReplaceAll(src, "KEY", spelling)
			bad := source(t, t.TempDir(), "main.nutria", program)
			if got := Check(bad, nil).Diagnostics; len(got) == 0 {
				t.Fatal("unreachable statement accepted")
			}
			good := source(t, t.TempDir(), "main.nutria", strings.ReplaceAll(program, "    Println(\"unreachable\")\n", ""))
			if got := Check(good, nil).Diagnostics; len(got) != 0 {
				t.Fatalf("check: %v", got)
			}
			var out bytes.Buffer
			if err := Run(good, &out); err != nil || out.String() != "5 3 8 null null\n" {
				t.Fatalf("output %q error %v", out.String(), err)
			}
		})
	}
}

func TestReturnKeywordDiagnosticSpans(t *testing.T) {
	for _, spelling := range []string{"ret", "return"} {
		for _, tc := range []struct {
			name, program string
			code          string
			static        bool
		}{
			{"Main", "pkg main\nfun Main() { if true { KEY 1 } }\n", token.InvalidMainReturn, true},
			{"test", "pkg main\nfun Main() {}\ntest \"bad\" { KEY 1 }\n", token.InvalidTestReturn, true},
			{"static mismatch", "pkg main\nfun F() Int { KEY \"x\" }\nfun Main() { F() }\n", token.ReturnContractMismatch, true},
			{"runtime mismatch", "pkg main\nfun F(x) Int { KEY x }\nfun Main() { F(\"x\") }\n", token.ReturnContractMismatch, false},
			{"bare", "pkg main\nfun F() Int { KEY }\nfun Main() { F() }\n", token.ReturnContractMismatch, true},
		} {
			t.Run(spelling+"/"+tc.name, func(t *testing.T) {
				entry := source(t, t.TempDir(), "main.nutria", strings.ReplaceAll(tc.program, "KEY", spelling))
				verify := func(d *token.Diagnostic) {
					t.Helper()
					if d.Code != tc.code || d.Range != token.WordSpan(d.At, spelling) {
						t.Fatalf("wrong diagnostic span: %+v", d)
					}
				}
				got := Check(entry, nil).Diagnostics
				if tc.static {
					if len(got) != 1 {
						t.Fatalf("check: %v", got)
					}
					verify(got[0])
				} else if len(got) != 0 {
					t.Fatalf("unexpected static: %v", got)
				}
				var d *token.Diagnostic
				if err := Run(entry, io.Discard); !errors.As(err, &d) {
					t.Fatalf("runtime: %v", err)
				}
				verify(d)
			})
		}
	}
}
