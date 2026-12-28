package compiler

import (
	"fmt"

	"github.com/nutria-lang/nutriac/ast"
	"github.com/nutria-lang/nutriac/token"
)

type captureRef struct {
	name string
	at   token.Pos
}

type closurePlan struct {
	fn    *function
	names []captureRef
}

// Only snapshots and approved immutable handles are retained. No frame, collection or
// parent closure is retained by an anonymous function.
func (m *machine) closeFunction(f *frame, expr *ast.Expr) *function {
	plan := m.closures[expr]
	if plan == nil {
		m.closureError(expr.At, "anonymous function has no validated capture plan")
	}
	fn := *plan.fn
	if len(plan.names) != 0 {
		m.charge(expr.At, len(plan.names))
		fn.captured = make(map[string]any, len(plan.names))
		for _, name := range plan.names {
			value, ok := f.find(name.name, false)
			if !ok {
				m.closureError(name.at, "capture is unavailable: "+name.name)
			}
			switch value.(type) {
			case nil, bool, int64, float64, string, *enumValue:
				fn.captured[name.name] = value
			default:
				if parallelExperimentEnabled && parallelImmutableCapture(value) {
					fn.captured[name.name] = value
					continue
				}
				m.report(&token.Diagnostic{At: name.at, Range: token.WordSpan(name.at, name.name), Code: token.InvalidClosure,
					Message: fmt.Sprintf("cannot capture %s %q; only scalar values can be captured", typeName(value), name.name),
					Hint:    "Extract the scalar before creating the closure, or pass the value as an argument."})
			}
		}
	}
	return &fn
}

func isClosure(value any) bool {
	fn, ok := value.(*function)
	return ok && fn.anonymous
}

// Keep cold diagnostic construction out of callers.
//
//go:noinline
func (m *machine) closureError(at token.Pos, message string) {
	panic(&token.Diagnostic{At: at, Code: token.InvalidClosure, Message: message})
}

func closureReturnDiagnostic(expr *ast.Expr) *token.Diagnostic {
	var span token.Span
	switch expr.Kind {
	case "identifier":
		span = token.WordSpan(expr.At, expr.Text)
	case "closure":
		span = token.WordSpan(expr.At, "fun")
	}
	return &token.Diagnostic{At: expr.At, Range: span, Code: token.InvalidClosure, Message: "cannot return a closure"}
}

func (m *machine) requireStorable(at token.Pos, value any) {
	if isClosure(value) {
		m.closureError(at, "cannot store a closure in a collection")
	}
}
