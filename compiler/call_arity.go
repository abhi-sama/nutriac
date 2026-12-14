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

// Check only direct calls to named Nutria functions. A native built-in
// has no shared signature here. Locals, callbacks, and methods may resolve
// to different values at runtime, so do not guess their arity.
func (m *machine) checkCallArity(e *ast.Expr, fn *function, visible map[string]token.Pos) {
	if e.Kind != "call" {
		return
	}
	callee := e.Args[0]
	var pkg *module
	switch callee.Kind {
	case "identifier":
		if _, local := visible[callee.Text]; local || fn.imports[callee.Text] != nil {
			return
		}
		pkg = fn.pkg
	case "member":
		base := callee.Args[0]
		if base.Kind != "identifier" || !exported(callee.Text) {
			return
		}
		if _, local := visible[base.Text]; local || fn.ambiguousImports[base.Text] {
			return
		}
		pkg = fn.imports[base.Text]
	default:
		return
	}
	if pkg == nil || pkg.partial || pkg.ambiguous[callee.Text] {
		return
	}
	if target := pkg.funcs[callee.Text]; target != nil {
		expected, actual := len(target.decl.Params), len(e.Args)-1
		if expected != actual {
			m.report(wrongArgumentCount(e.At, target.decl.Name.Text, expected, actual))
		}
	}
}
