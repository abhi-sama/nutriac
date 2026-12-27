package compiler

import (
	"fmt"

	"github.com/nutria-lang/nutriac/ast"
	"github.com/nutria-lang/nutriac/token"
)

func discardedResult(s ast.Stmt) *token.Diagnostic {
	span := s.Value.Range
	if span.Valid() {
		span = token.Between(s.At, token.Point{Line: span[2], Column: span[3]})
	}
	return &token.Diagnostic{
		At: s.At, Range: span, Code: token.DiscardedResult,
		Message: "Result discarded implicitly",
		Hint:    "Handle the Result with match, or use let _ = … to discard it intentionally.",
	}
}

type inputFailure struct{ code, message string }

type inputResult struct {
	value   any
	failure *inputFailure
}

// Keep error construction out of successful native call sites.
//
//go:noinline
func failInput(code, format string, args ...any) {
	panic(&inputFailure{code, fmt.Sprintf(format, args...)})
}

// Only explicitly classified input failures become result values. Runtime
// diagnostics (including limits and path violations) retain their fatal path.
func captureInput(read func() any) (r inputResult) {
	defer func() {
		if v := recover(); v != nil {
			failure, ok := v.(*inputFailure)
			if !ok {
				panic(v)
			}
			r = inputResult{failure: failure}
		}
	}()
	return inputResult{value: read()}
}

func (r inputResult) requireValue(m *machine, at token.Pos) any {
	if r.failure != nil {
		if m.embedded != nil && r.failure.code == "not_found" {
			failEmbedded(at, token.EmbeddedNotFound, r.failure.message)
		}
		m.fail(at, "%s", r.failure.message)
	}
	return r.value
}

func resultModule() *module {
	return &module{name: "result", native: map[string]builtin{
		"Ok": inspectResult("Ok", func(_ *machine, _ token.Pos, r inputResult) any {
			return r.failure == nil
		}),
		"Value": inspectResult("Value", func(m *machine, at token.Pos, r inputResult) any {
			if r.failure != nil {
				m.fail(at, "result.Value requires a successful result (%s)", r.failure.code)
			}
			return r.value
		}),
		"Code": inspectResult("Code", func(m *machine, at token.Pos, r inputResult) any {
			if r.failure == nil {
				m.fail(at, "result.Code requires a failed result")
			}
			return r.failure.code
		}),
		"Error": inspectResult("Error", func(m *machine, at token.Pos, r inputResult) any {
			if r.failure == nil {
				m.fail(at, "result.Error requires a failed result")
			}
			return r.failure.message
		}),
	}}
}
func inspectResult(name string, inspect func(*machine, token.Pos, inputResult) any) builtin {
	return func(m *machine, at token.Pos, args []any) any {
		if len(args) != 1 {
			m.fail(at, "result.%s expects one result", name)
		}
		r, ok := args[0].(inputResult)
		if !ok {
			m.fail(at, "result.%s expects a result, got %s", name, typeName(args[0]))
		}
		return inspect(m, at, r)
	}
}

func (m *machine) matchResult(f *frame, s ast.Stmt) (any, flow) {
	value := m.eval(f, s.Value)
	r, ok := value.(inputResult)
	if !ok {
		m.fail(s.Value.At, "match expects a result, got %s", typeName(value))
	}
	if r.failure == nil {
		arm := s.Match.Success
		return m.block(f, arm.Body, armScope(arm.Names, []any{r.value}))
	}
	arm := s.Match.Failure
	return m.block(f, arm.Body, armScope(arm.Names, []any{r.failure.code, r.failure.message}))
}

func armScope(names []token.Token, values []any) map[string]any {
	var scope map[string]any
	for i, name := range names {
		if name.Text == "_" {
			continue
		}
		if scope == nil {
			scope = make(map[string]any, len(names))
		}
		scope[name.Text] = values[i]
	}
	return scope
}
