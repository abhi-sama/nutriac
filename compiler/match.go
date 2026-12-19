package compiler

import (
	"fmt"

	"github.com/nutria-lang/nutriac/ast"
	"github.com/nutria-lang/nutriac/token"
)

func (m *machine) validateCases(fn *function, s ast.Stmt, enumSubject func(*ast.Expr) *enumType, visible map[string]token.Pos, query *definitionQuery) {
	arms := s.Cases
	if len(arms) == 0 {
		return
	}
	known := enumSubject(s.Value)
	var tupleEnums []*enumType
	if query == nil && m.hasEnums && s.Value.Kind == "tuple" {
		for i, e := range s.Value.Args {
			if kind := enumSubject(e); kind != nil {
				if tupleEnums == nil {
					tupleEnums = make([]*enumType, len(s.Value.Args))
				}
				tupleEnums[i] = kind
			}
		}
	}
	types := make(map[string]token.Pos)
	// Only scalar literals enter this map. Interface keys preserve the
	// same type-sensitive equality as ==, including signed Float zero.
	literals := make(map[any]token.Pos)
	var variants map[*enumValue]token.Pos
	var tuples map[int]*tupleCoverage
	covered := 0
	invalidEnumArm := false
	var head *ast.ValueMatchArm
	var first any
	for i := range arms {
		arm := &arms[i]
		if arm.Tuple == nil {
			head = nil
		}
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
		if arm.Variant != nil {
			variant, _ := m.resolveEnumVariant(fn, arm.Variant, visible, query, true)
			if variant == nil {
				invalidEnumArm = true
				continue
			}
			if known != nil && variant.kind != known {
				report(fmt.Sprintf("unreachable case: %s cannot match %s", variant.kind.label(), known.label()), "Use a variant of the subject’s enum.")
				invalidEnumArm = true
				continue
			}
			if prior, dup := variants[variant]; dup {
				unreachable(prior, "Remove the duplicate variant case.")
				continue
			}
			if variants == nil {
				variants = make(map[*enumValue]token.Pos)
			}
			variants[variant] = t.At
			if variant.kind == known {
				covered++
			}
			continue
		}
		if arm.Tuple != nil {
			keys, valid := m.tupleCaseKeys(fn, arm.Tuple, visible, query)
			if !valid || !m.validateTupleCaseEnums(arm.Tuple, keys, tupleEnums) {
				head = nil
				continue
			}
			// Group only adjacent arms with an equal, non-wildcard first
			// predicate and the same arity. Guards remain on their arms.
			if m.check == nil {
				arm.TupleFollowers = 0
				if _, wildcard := keys[0].(tupleWildcard); wildcard {
					head = nil
				} else if head != nil && len(head.Tuple) == len(keys) && first == keys[0] {
					head.TupleFollowers++
				} else {
					head, first = arm, keys[0]
				}
			}
			if known != nil {
				report(fmt.Sprintf("unreachable case: a tuple cannot match %s", known.label()), "Use a qualified enum variant.")
				continue
			}
			if prior, ok := types["Tuple"]; ok {
				unreachable(prior, "Move this tuple case above the earlier Tuple case or remove it.")
				continue
			}
			root := tuples[len(keys)]
			if prior, ok := root.covers(keys); ok {
				unreachable(prior, "Move this tuple case above the earlier case or remove it.")
				continue
			}
			if arm.Guard == nil {
				if root == nil {
					if tuples == nil {
						tuples = make(map[int]*tupleCoverage)
					}
					root = &tupleCoverage{}
					tuples[len(keys)] = root
				}
				root.add(keys, t.At)
			}
			continue
		}
		if known != nil {
			report(fmt.Sprintf("unreachable case: expected a variant of %s", known.label()), "Use a qualified enum variant.")
			continue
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
	if query != nil || s.Else != nil || invalidEnumArm {
		return
	}
	if known == nil {
		m.enumError(s.At, token.WordSpan(s.At, "match"), "match requires else unless an explicit enum contract proves it is exhaustive")
	} else if covered != len(known.variants) {
		for _, v := range known.order {
			if _, ok := variants[known.variants[v.Text]]; !ok {
				m.enumError(s.At, token.WordSpan(s.At, "match"), "non-exhaustive match on %s: missing %s.%s; add the missing cases or else", known.label(), known.name.Text, v.Text)
				break
			}
		}
	}
}

// The parser admits only scalar literals (including null) here. Values
// of another type simply miss; pattern matching does not invoke Nutria ==.
func scalarPatternMatches(value, literal any) bool {
	return value == literal
}

func (m *machine) matchValue(f *frame, s ast.Stmt) (any, flow) {
	var value any
	var pair [2]any
	var items []any
	kind := "Tuple"
	if s.Value.Kind == "tuple" && len(s.Value.Args) == len(pair) {
		// A pair used immediately for matching need not allocate a tuple.
		// Reify it only if an outer type case binds the whole value.
		m.evalMatchPair(f, s.Value, &pair)
		items = pair[:]
	} else {
		value = m.eval(f, s.Value)
		if _, ok := value.(inputResult); ok {
			m.fail(s.Value.At, "expected an ordinary value, got a Result; use ok and err arms")
		}
		kind = contractKind(value)
		if t, ok := value.(*tupleValue); ok {
			items = t.items
		}
	}
	for i := 0; i < len(s.Cases); {
		arm := &s.Cases[i]
		i++
		m.step(arm.Pattern.At)
		if arm.Tuple != nil {
			end := i + arm.TupleFollowers
			if len(items) != len(arm.Tuple) || !m.tupleSlotMatches(items[0], &arm.Tuple[0]) {
				i = end
				continue
			}
			for {
				if m.tupleCaseMatches(items[1:], arm.Tuple[1:]) &&
					(arm.Guard == nil || m.boolean(arm.Guard.At, m.eval(f, arm.Guard))) {
					return m.block(f, arm.Body, nil)
				}
				if i == end {
					break
				}
				arm = &s.Cases[i]
				i++
				m.step(arm.Pattern.At)
			}
		} else if arm.Variant != nil {
			if variant, ok := value.(*enumValue); ok && variant == m.enumValues[arm.Variant] {
				return m.block(f, arm.Body, nil)
			}
		} else if arm.Type != "" {
			if kind == arm.Type {
				if value == nil && items != nil && len(arm.Names) != 0 && arm.Names[0].Text != "_" {
					t := newTupleValue(len(items))
					copy(t.items, items)
					value = t
				}
				result, outcome := m.blockWhen(f, arm.Body, armScope(arm.Names, []any{value}), arm.Guard)
				if outcome != flowSkipArm {
					return result, outcome
				}
			}
		} else if items == nil && scalarPatternMatches(value, arm.Literal) {
			return m.block(f, arm.Body, nil)
		}
	}
	if s.Else == nil {
		m.enumError(s.At, token.WordSpan(s.At, "match"), "exhaustive enum match did not cover the runtime value")
	}
	return m.block(f, s.Else, nil)
}
