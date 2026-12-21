package compiler

import "github.com/nutria-lang/nutriac/ast"

// definiteReturnFallthrough intentionally does not require a structural
// return on every possible path. A dynamic branch, loop or call may exit
// in ways this checker cannot prove; those paths retain the runtime check.
// Recognize empty and simple straight-line bodies and literal if branches.
func definiteReturnFallthrough(stmts []ast.Stmt) bool {
	for _, s := range stmts {
		switch s.Kind {
		case "if":
			switch s.Value.Kind {
			case "true":
				if !definiteReturnFallthrough(s.Body) {
					return false
				}
			case "false":
				if !definiteReturnFallthrough(s.Else) {
					return false
				}
			default:
				return false
			}
		case "let", "assign", "expr":
			// No arbitrary calls (including explicit program failure),
			// nested evaluation, or inference of termination.
			if s.Value == nil {
				return false
			}
			switch s.Value.Kind {
			case "integer", "float", "string", "true", "false", "null", "identifier":
			default:
				return false
			}
		default:
			return false
		}
	}
	return true
}

// Only infer the kind of an operator's result on successful evaluation.
// Invalid or unknown operands are not a new static operand diagnostic.
func returnExpressionProof(e *ast.Expr, proof func(*ast.Expr) nominalProof) nominalProof {
	a := proof(e.Args[0]).other
	var kind string
	switch e.Kind {
	case "index":
		if a == "String" {
			kind = "String"
		}
	case "unary":
		switch e.Text {
		case "+", "-":
			if a == "Int" || a == "Float" {
				kind = a
			}
		case "~":
			if a == "Int" {
				kind = "Int"
			}
		case "!":
			if a == "Bool" {
				kind = "Bool"
			}
		}
	case "binary":
		b := proof(e.Args[1]).other
		if a != b || a == "" {
			break
		}
		switch e.Text {
		case "+", "-", "*", "/":
			if a == "Int" || a == "Float" || e.Text == "+" && a == "String" {
				kind = a
			}
		case "%", "&", "|", "^", "<<", ">>":
			if a == "Int" {
				kind = "Int"
			}
		case "<", "<=", ">", ">=":
			if a == "Int" || a == "Float" || a == "String" {
				kind = "Bool"
			}
		case "==", "!=", "&&", "||":
			if a == "Bool" || (e.Text == "==" || e.Text == "!=") && (a == "Int" || a == "Float" || a == "String" || a == "null") {
				kind = "Bool"
			}
		}
	}
	return nominalProof{other: kind}
}
