package compiler

import (
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"

	"github.com/nutria-lang/nutriac/token"
)

func TestLiteralArithmeticDiagnosticParity(t *testing.T) {
	for _, tc := range []struct{ expr, text, op string }{
		{`"a" + 1`, "string and integer", "+"},
		{`1 + 2.0`, "integer and float", "+"},
		{`1.0 - true`, "float and boolean", "-"},
		{`null * 2`, "null and integer", "*"},
		{`1 / ""`, "integer and string", "/"},
		{`3.0 % -2.0`, "not defined for floats", "%"},
		{`[1] + [2]`, "list and list", "+"},
		{`(1, 2) - 1`, "tuple and integer", "-"},
	} {
		t.Run(tc.expr, func(t *testing.T) {
			const prefix = "fun Main() { let value = "
			p := source(t, t.TempDir(), "main.nutria", "pkg main\n"+prefix+tc.expr+" }\n")
			found := Check(p, nil).Diagnostics
			var d *token.Diagnostic
			err := Run(p, io.Discard)
			col := int32(len(prefix) + strings.Index(tc.expr, " "+tc.op+" ") + 2)
			if len(found) != 1 || !errors.As(err, &d) || d.Code != token.InvalidArithmeticOperands ||
				found[0].Code != d.Code || found[0].Range != d.Range ||
				d.Range != (token.Span{2, col, 2, col + 1}) || found[0].Message != d.Message ||
				!strings.Contains(d.Message, tc.text) {
				t.Fatalf("check %v; run %v; want N3027 at operator column %d", found, err, col)
			}
		})
	}
}

func TestLiteralArithmeticCheckDoesNotEvaluateValuesOrInferVariables(t *testing.T) {
	p := source(t, t.TempDir(), "main.nutria", `pkg main
fun Main() {
    let a = "a"
    Println(a + 1)
    Println(1 / 0)
    Println(9223372036854775807 + 1)
    Println(1e300 * 1e300)
    Println("a" + "b", -2 + +3, 5 % 3, 5.0 / 2.0)
    Println(1 == 1.0, true || false)
}
`)
	if found := Check(p, nil).Diagnostics; len(found) != 0 {
		t.Fatalf("operand check exceeded its scope: %v", found)
	}
	for _, expr := range []string{"1 / 0", "9223372036854775807 + 1", "1e300 * 1e300"} {
		p := source(t, t.TempDir(), "main.nutria", fmt.Sprintf("pkg main\nfun Main() { Println(%s) }", expr))
		var d *token.Diagnostic
		if err := Run(p, io.Discard); !errors.As(err, &d) || d.Code == token.InvalidArithmeticOperands {
			t.Fatalf("expected existing value-level runtime error for %s, got %v", expr, err)
		}
	}
}

func TestArithmeticOperandTypeRulesStayInSync(t *testing.T) {
	operands := []any{int64(2), float64(2), "str", true, nil, &list{}, newOrdered(false), newOrdered(true)}
	for _, op := range []string{"+", "-", "*", "/", "%"} {
		for _, left := range operands {
			for _, right := range operands {
				at := token.Pos{File: "operator", Line: 1, Column: 1}
				want := arithmeticOperandDiagnostic(at, op, typeName(left), typeName(right))
				var err error
				func() {
					m := machine{}
					defer m.captureDiagnostic(&err)
					m.binary(at, op, left, right)
				}()
				if want == nil {
					if err != nil {
						t.Errorf("unexpected error for %s %s %s: %v", typeName(left), op, typeName(right), err)
					}
				} else {
					var d *token.Diagnostic
					if !errors.As(err, &d) || d.Code != want.Code || d.Message != want.Message {
						t.Errorf("diagnostics differ for %s %s %s: %v, want %v", typeName(left), op, typeName(right), err, want)
					}
				}
			}
		}
	}
}
