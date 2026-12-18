package compiler

import (
	"fmt"

	"github.com/nutria-lang/nutriac/ast"
	"github.com/nutria-lang/nutriac/token"
)

func wrongArgumentCount(at token.Pos, name string, expected, actual int) *token.Diagnostic {
	return &token.Diagnostic{
		At: at, Range: token.WordSpan(at, "("), Code: token.ArgumentCount,
		Message: fmt.Sprintf("%s expects %d arguments, got %d", name, expected, actual),
	}
}

func invalidLenType(at token.Pos) *token.Diagnostic {
	return &token.Diagnostic{At: at, Range: token.WordSpan(at, "("), Code: token.InvalidValueType,
		Message: "Len expects a string, list, dictionary, or set"}
}

// A native builtin or a function stored in a local has no known declaration.
func directCallTarget(callee *ast.Expr, fn *function, visible map[string]token.Pos) *function {
	var pkg *module
	switch callee.Kind {
	case "identifier":
		if _, local := visible[callee.Text]; local || fn.imports[callee.Text] != nil {
			return nil
		}
		pkg = fn.pkg
	case "member":
		base := callee.Args[0]
		if base.Kind != "identifier" || !exported(callee.Text) {
			return nil
		}
		if _, local := visible[base.Text]; local || fn.ambiguousImports[base.Text] {
			return nil
		}
		pkg = fn.imports[base.Text]
	default:
		return nil
	}
	if pkg == nil || pkg.partial || pkg.ambiguous[callee.Text] {
		return nil
	}
	return pkg.funcs[callee.Text]
}

// Check only direct calls to named Nutria functions here. Method contracts
// are checked separately when their receiver is proven.
func (m *machine) checkCallArity(e *ast.Expr, fn *function, visible map[string]token.Pos) *function {
	target := directCallTarget(e.Args[0], fn, visible)
	if target != nil {
		expected, actual := len(target.decl.Params), len(e.Args)-1
		if expected != actual {
			m.report(wrongArgumentCount(e.At, target.decl.Name.Text, expected, actual))
		}
	} else if callee := e.Args[0]; callee.Kind == "identifier" && callee.Text == "Len" {
		// Do not infer arity for aliases or mistake a shadowing binding
		// (even an unresolved or ambiguous declaration) for the builtin.
		if _, local := visible[callee.Text]; !local && fn.imports[callee.Text] == nil &&
			!fn.ambiguousImports[callee.Text] && !fn.pkg.partial && !fn.pkg.ambiguous[callee.Text] {
			if len(e.Args) != 2 {
				m.report(wrongArgumentCount(e.At, "Len", 1, len(e.Args)-1))
			} else if kind, known := literalOperandType(e.Args[1]); known {
				switch kind {
				case "string", "list", "dictionary", "set":
				default:
					m.report(invalidLenType(e.At))
				}
			}
		}
	}
	return target
}
