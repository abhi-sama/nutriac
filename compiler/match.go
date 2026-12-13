package compiler

import (
	"fmt"

	"github.com/nutria-lang/nutriac/ast"
	"github.com/nutria-lang/nutriac/token"
)

func (m *machine) validateCases(arms []ast.ValueMatchArm) {
	if len(arms) == 0 {
		return
	}
	types := make(map[string]token.Pos)
	// Only scalar literals enter this map. Interface keys preserve the
	// same type-sensitive equality as ==, including signed Float zero.
	literals := make(map[any]token.Pos)
	for _, arm := range arms {
		if m.diagnosticLimitReached() {
			return
		}
		t := arm.Pattern
		report := func(message, hint string) {
			m.report(&token.Diagnostic{At: t.At, Range: t.Span(), Code: token.InvalidMatch, Message: message, Hint: hint})
		}
		unreachable := func(prior token.Pos, hint string) {
			report(fmt.Sprintf("unreachable case: already covered by case at %d:%d", prior.Line, prior.Column), hint)
		}
		if arm.Type != "" {
			if !knownContract(arm.Type) {
				report(fmt.Sprintf("unknown match type %q", arm.Type), "Use Int, Float, Bool, String, List, Dict, Set, or Tuple.")
				continue
			}
			if prior, ok := types[arm.Type]; ok {
				unreachable(prior, "Remove this case or narrow the earlier case with a guard.")
				continue
			}
			if yes, ok := literals[true]; arm.Type == "Bool" && ok {
				if no, ok := literals[false]; ok {
					report(fmt.Sprintf("unreachable Bool case: true and false are already covered at %d:%d and %d:%d", yes.Line, yes.Column, no.Line, no.Column), "Remove the Bool case or combine the earlier cases.")
					continue
				}
			}
			// A guarded type arm does not prove coverage of any value.
			if arm.Guard == nil {
				types[arm.Type] = t.At
			}
			continue
		}
		if prior, ok := types[contractKind(arm.Literal)]; ok {
			unreachable(prior, "Move this literal above the earlier type case or remove it.")
			continue
		}
		if prior, ok := literals[arm.Literal]; ok {
			unreachable(prior, "Remove the duplicate literal case.")
			continue
		}
		literals[arm.Literal] = t.At
	}
}

func (m *machine) matchValue(f *frame, s ast.Stmt) (any, flow) {
	value := m.eval(f, s.Value)
	if _, ok := value.(inputResult); ok {
		m.fail(s.Value.At, "expected an ordinary value, got a Result; use ok and err arms")
	}
	kind := contractKind(value)
	for _, arm := range s.Cases {
		m.step(arm.Pattern.At)
		if arm.Type != "" {
			if kind == arm.Type {
				result, outcome := m.blockWhen(f, arm.Body, armScope(arm.Names, []any{value}), arm.Guard)
				if outcome != flowSkipArm {
					return result, outcome
				}
			}
		} else if m.binary(arm.Pattern.At, "==", value, arm.Literal).(bool) {
			return m.block(f, arm.Body, nil)
		}
	}
	return m.block(f, s.Else, nil)
}
