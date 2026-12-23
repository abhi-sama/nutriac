package compiler

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/nutria-lang/nutriac/ast"
	"github.com/nutria-lang/nutriac/token"
)

func captureLeafEval(run func() any) (value any, failure any) {
	defer func() { failure = recover() }()
	return run(), nil
}

func TestExpressionLeafBoundaryAndAccounting(t *testing.T) {
	at := token.Pos{File: "fixture.nutria", Line: 2, Column: 3}
	variant := &enumValue{}
	enum := &ast.Expr{Kind: "enumVariant", At: at}
	f := &frame{fn: &function{pkg: &module{}, paramSlots: map[string]int{"arg": 0}, captured: map[string]any{"captured": int64(8)}}, params: [4]any{int64(7)}, scopes: []map[string]any{{"x": int64(42)}}}
	for _, tc := range []struct {
		name string
		expr *ast.Expr
		want any
	}{
		{"variable", &ast.Expr{Kind: "identifier", Text: "x", At: at}, int64(42)},
		{"parameter", &ast.Expr{Kind: "identifier", Text: "arg", At: at}, int64(7)},
		{"capture", &ast.Expr{Kind: "identifier", Text: "captured", At: at}, int64(8)},
		{"integer", &ast.Expr{Kind: "integer", Text: "42", At: at}, int64(42)},
		{"float", &ast.Expr{Kind: "float", Text: "1.25", At: at}, 1.25},
		{"string", &ast.Expr{Kind: "string", StringValue: "hello", At: at}, "hello"},
		{"true", &ast.Expr{Kind: "true", At: at}, true},
		{"false", &ast.Expr{Kind: "false", At: at}, false},
		{"null", &ast.Expr{Kind: "null", At: at}, nil},
		{"enum", enum, variant},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := machine{nesting: maxEvalNesting - 1, enumValues: map[*ast.Expr]*enumValue{enum: variant}}
			if got := m.evalArg(f, tc.expr, false); !reflect.DeepEqual(got, tc.want) || m.steps != 1 || m.nesting != maxEvalNesting-1 {
				t.Fatalf("value %v, steps %d, nesting %d", got, m.steps, m.nesting)
			}
			m = machine{nesting: maxEvalNesting}
			_, failure := captureLeafEval(func() any { return m.evalArg(f, tc.expr, false) })
			d, ok := failure.(*token.Diagnostic)
			if !ok || d.At != at || d.Message != "expression evaluation limit exceeded" || m.steps != 1 || m.nesting != maxEvalNesting {
				t.Fatalf("failure %v, steps %d, nesting %d", failure, m.steps, m.nesting)
			}
		})
	}
}

func TestExpressionLeafFailurePrecedence(t *testing.T) {
	at := token.Pos{File: "fixture.nutria", Line: 2, Column: 3}
	f := &frame{fn: &function{pkg: &module{}}}
	for _, tc := range []struct {
		e    *ast.Expr
		want string
	}{
		{&ast.Expr{Kind: "identifier", Text: "missing", At: at}, "undefined name missing"},
		{&ast.Expr{Kind: "integer", Text: "9223372036854775808", At: at}, "integer literal is out of range"},
		{&ast.Expr{Kind: "float", Text: "1e999", At: at}, "float literal is out of range"},
	} {
		m := machine{nesting: maxEvalNesting - 1}
		_, failure := captureLeafEval(func() any { return m.evalArg(f, tc.e, false) })
		d, ok := failure.(*token.Diagnostic)
		if !ok || d.At != at || d.Message != tc.want || m.steps != 1 || m.nesting != maxEvalNesting-1 {
			t.Fatalf("failure %v, steps %d, nesting %d", failure, m.steps, m.nesting)
		}
		m = machine{nesting: maxEvalNesting, stepBudgetDelta: -DefaultRunSteps}
		_, failure = captureLeafEval(func() any { return m.evalArg(f, tc.e, false) })
		d, ok = failure.(*token.Diagnostic)
		if !ok || d.At != at || !strings.Contains(d.Message, "execution step limit exceeded") || m.steps != 0 || m.nesting != maxEvalNesting {
			t.Fatalf("budget precedence %v", failure)
		}
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		m = machine{nesting: maxEvalNesting, embedded: &embeddedRun{ctx: ctx, done: ctx.Done()}}
		_, failure = captureLeafEval(func() any { return m.evalArg(f, tc.e, false) })
		if c, ok := failure.(embeddedCancellation); !ok || c.err != context.Canceled || m.steps != 0 || m.nesting != maxEvalNesting {
			t.Fatalf("cancellation precedence %v", failure)
		}
	}
	childAt := token.Pos{File: at.File, Line: 3, Column: 8}
	e := &ast.Expr{Kind: "binary", Text: "+", At: at, Args: []*ast.Expr{{Kind: "integer", Text: "1", At: childAt}, {Kind: "integer", Text: "2", At: at}}}
	m := machine{nesting: maxEvalNesting - 1}
	_, failure := captureLeafEval(func() any { return m.evalArg(f, e, false) })
	d, ok := failure.(*token.Diagnostic)
	if !ok || d.At != childAt || d.Message != "expression evaluation limit exceeded" || m.steps != 2 || m.nesting != maxEvalNesting-1 {
		t.Fatalf("nested failure %v, steps %d, nesting %d", failure, m.steps, m.nesting)
	}
}

func TestExpressionLeafPreservesBorrowedLine(t *testing.T) {
	e := &ast.Expr{Kind: "identifier", Text: "line"}
	holder := &streamBinding{line: "original"}
	f := &frame{fn: &function{pkg: &module{}}, scopes: []map[string]any{{"line": holder}}}
	m := machine{}
	if got := m.evalArg(f, e, true); got != holder || holder.boxed != nil {
		t.Fatal("borrowed line was boxed")
	}
	saved := m.evalArg(f, e, false)
	holder.line, holder.boxed = "next", nil
	if saved != "original" || m.evalArg(f, e, false) != "next" || m.steps != 3 {
		t.Fatal("line ownership or step accounting changed")
	}
	f.scopes = nil
	f.compact = &compactFrame{used: 1, bindings: [compactWidth]localBinding{{name: "line", value: holder}}}
	if got := m.evalArg(f, e, true); got != holder {
		t.Fatal("compact binding changed")
	}
}
