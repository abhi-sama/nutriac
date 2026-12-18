package compiler

import (
	"fmt"

	"github.com/nutria-lang/nutriac/ast"
	"github.com/nutria-lang/nutriac/token"
)

func arithmeticOperator(op string) bool {
	switch op {
	case "+", "-", "*", "/", "%":
		return true
	}
	return false
}

// Shared by static diagnostics and the runtime's bad-operand path. Valid
// runtime arithmetic continues to dispatch on concrete Go types as before.
func arithmeticOperandDiagnostic(at token.Pos, op, left, right string) *token.Diagnostic {
	var message string
	if left == right {
		switch left {
		case "integer":
			return nil
		case "float":
			if op != "%" {
				return nil
			}
			message = fmt.Sprintf("%s is not defined for floats", op)
		case "string":
			if op == "+" {
				return nil
			}
		}
	}
	if message == "" {
		message = fmt.Sprintf("%s is not defined for %s and %s", op, left, right)
	}
	return &token.Diagnostic{At: at, Range: token.WordSpan(at, op), Code: token.InvalidArithmeticOperands, Message: message}
}

func literalOperandType(e *ast.Expr) (string, bool) {
	kind := e.Kind
	if kind == "unary" && (e.Text == "-" || e.Text == "+") {
		kind = e.Args[0].Kind
		if kind != "integer" && kind != "float" {
			return "", false
		}
	}
	switch kind {
	case "integer", "float", "string", "null", "list", "dict", "set", "tuple":
		if kind == "dict" {
			return "dictionary", true
		}
		return kind, true
	case "true", "false":
		return "boolean", true
	}
	return "", false
}

func (m *machine) checkBooleanLiteral(e *ast.Expr) {
	if kind, known := literalOperandType(e); known && kind != "boolean" {
		m.report(expectedBoolean(e.At, kind))
	}
}

func (m *machine) checkLiteralArithmetic(e *ast.Expr) {
	if e.Kind != "binary" || !arithmeticOperator(e.Text) {
		return
	}
	left, ok := literalOperandType(e.Args[0])
	if !ok {
		return
	}
	right, ok := literalOperandType(e.Args[1])
	if !ok {
		return
	}
	if d := arithmeticOperandDiagnostic(e.At, e.Text, left, right); d != nil {
		m.report(d)
	}
}
