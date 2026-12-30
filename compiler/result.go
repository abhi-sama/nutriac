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

// A Result never equals its payload, and null never means that it failed, so a
// comparison that yields false for both would hide a mistake.
func resultComparison(at token.Pos, op string) *token.Diagnostic {
	return &token.Diagnostic{At: at, Range: token.WordSpan(at, op), Code: token.ResultComparison,
		Message: "a Result does not support " + op,
		Hint:    "Handle it with match, or use result.Ok, result.Value or result.Code from core/result.",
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
	return &module{name: "result", callModes: map[string]nativeCallMode{"Failure": nativeSpan}, native: map[string]builtin{
		"Success": resultSuccess,
		"Failure": resultFailure,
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

// Script-created Results use the same representation as native Results.
// Only the constructors validate user-provided data; fatal diagnostics are
// never captured or converted into Results.
func resultSuccess(m *machine, at token.Pos, args []any) any {
	if len(args) != 1 {
		panic(wrongArgumentCount(at, "result.Success", 1, len(args)))
	}
	m.step(at)
	if isClosure(args[0]) {
		m.closureError(at, "cannot store a closure in a Result")
	}
	return inputResult{value: args[0]}
}

const resultCodeMessage = "result.Failure: code must be 1–64 ASCII characters in lowercase snake_case"

func validResultCode(code string) bool {
	if len(code) == 0 || len(code) > 64 || code[0] < 'a' || code[0] > 'z' {
		return false
	}
	for i := 1; i < len(code); i++ {
		c := code[i]
		if c == '_' {
			if i+1 == len(code) || code[i-1] == '_' {
				return false
			}
		} else if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9') {
			return false
		}
	}
	return true
}

func resultCodeDiagnostic(at token.Pos, span token.Span) *token.Diagnostic {
	return &token.Diagnostic{At: at, Range: span, Code: token.InvalidResultCode, Message: resultCodeMessage}
}

//go:noinline
func (m *machine) failResultArgument(at token.Pos, index int, invalidCode bool) {
	var span token.Span
	if e := m.nativeCall; e != nil && e.At == at && len(e.Args) == 3 {
		at, span = e.Args[index+1].At, e.Args[index+1].Range
	}
	if invalidCode {
		panic(resultCodeDiagnostic(at, span))
	}
	panic(&token.Diagnostic{At: at, Range: span, Code: token.InvalidValueType,
		Message: fmt.Sprintf("result.Failure: argument %d expects String", index+1)})
}

func resultFailure(m *machine, at token.Pos, args []any) any {
	if len(args) != 2 {
		panic(wrongArgumentCount(at, "result.Failure", 2, len(args)))
	}
	code, ok := args[0].(string)
	if !ok {
		m.failResultArgument(at, 0, false)
	}
	message, ok := args[1].(string)
	if !ok {
		m.failResultArgument(at, 1, false)
	}
	m.step(at)
	if !validResultCode(code) {
		m.failResultArgument(at, 0, true)
	}
	return inputResult{failure: &inputFailure{code: code, message: message}}
}

// Share the inspection wrapper instead of duplicating its body per export.
//
//go:noinline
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
		return m.matchArmBlock(f, arm.Body, arm.Names, []any{r.value}, nil)
	}
	arm := s.Match.Failure
	return m.matchArmBlock(f, arm.Body, arm.Names, []any{r.failure.code, r.failure.message}, nil)
}

// A selected typed or Result arm owns its pattern bindings as well as any
// declarations inside the body. Restore the pre-arm floor even on guard
// rejection, return, loop control or a diagnostic panic.
func (m *machine) matchArmBlock(f *frame, body []ast.Stmt, names []token.Token, values []any, guard *ast.Expr) (any, flow) {
	local := f.compact
	var scope map[string]any
	if local != nil {
		defer local.reset(local.used)
	}
	for i, name := range names {
		if name.Text == "_" {
			continue
		}
		if local != nil {
			local.bindings[local.used] = localBinding{name.Text, values[i]}
			local.used++
		} else {
			if scope == nil {
				scope = make(map[string]any, len(names))
			}
			scope[name.Text] = values[i]
		}
	}
	if local != nil {
		return m.runBlock(f, body, guard)
	}
	return m.blockWhen(f, body, scope, guard)
}
