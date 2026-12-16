package compiler

import (
	"fmt"

	"github.com/nutria-lang/nutriac/ast"
	"github.com/nutria-lang/nutriac/token"
)

// A key is a scalar, a resolved enum value, or this marker (not null).
type tupleWildcard struct{}

func (m *machine) tupleCaseKeys(fn *function, slots []ast.TupleMatchSlot, visible map[string]token.Pos, query *definitionQuery) ([]any, bool) {
	keys := make([]any, len(slots))
	valid := true
	for i, slot := range slots {
		switch {
		case slot.Wildcard:
			keys[i] = tupleWildcard{}
		case slot.Variant != nil:
			v, _ := m.resolveEnumVariant(fn, slot.Variant, visible, query, true)
			keys[i] = v
			valid = valid && v != nil
		default:
			keys[i] = slot.Literal
		}
	}
	return keys, valid
}

// Only use explicit enum contracts for an inline subject of the same arity.
func (m *machine) validateTupleCaseEnums(slots []ast.TupleMatchSlot, keys []any, expected []*enumType) bool {
	if len(slots) != len(expected) {
		return true
	}
	for i, kind := range expected {
		if kind == nil {
			continue
		}
		variant, ok := keys[i].(*enumValue)
		if !ok || variant.kind == kind {
			continue
		}
		slot := slots[i]
		base := slot.Variant.Args[0]
		name := base.Text + "." + variant.name.Text
		if base.Kind == "member" {
			name = base.Args[0].Text + "." + name
		}
		m.report(&token.Diagnostic{At: slot.Pattern.At, Range: slot.Pattern.Span(), Code: token.InvalidMatch,
			Message: fmt.Sprintf("unreachable tuple case: slot %d expects a variant of %s, got %s", i+1, kind.label(), name),
			Hint:    "Use a variant of the expected enum or _ to match any value in this slot."})
		return false
	}
	return true
}

// Coverage only proves subsumption by one prior unguarded pattern. A trie
// follows only compatible prefixes and avoids rescanning unrelated patterns.
type tupleCoverage struct {
	exact    map[any]*tupleCoverage
	wildcard *tupleCoverage
	at       token.Pos
}

func (n *tupleCoverage) add(keys []any, at token.Pos) {
	for _, key := range keys {
		if _, wildcard := key.(tupleWildcard); wildcard {
			if n.wildcard == nil {
				n.wildcard = &tupleCoverage{}
			}
			n = n.wildcard
			continue
		}
		child := n.exact[key]
		if child == nil {
			child = &tupleCoverage{}
			if n.exact == nil {
				n.exact = make(map[any]*tupleCoverage)
			}
			n.exact[key] = child
		}
		n = child
	}
	n.at = at
}

func (n *tupleCoverage) covers(keys []any) (token.Pos, bool) {
	if n == nil {
		return token.Pos{}, false
	}
	type path struct {
		node *tupleCoverage
		i    int
	}
	var pending []path
	i := 0
	for {
		if i == len(keys) {
			return n.at, true
		}
		key := keys[i]
		i++
		if _, wildcard := key.(tupleWildcard); !wildcard {
			if exact := n.exact[key]; exact != nil {
				if n.wildcard != nil {
					pending = append(pending, path{n.wildcard, i})
				}
				n = exact
				continue
			}
		}
		if n.wildcard != nil {
			n = n.wildcard
			continue
		}
		if len(pending) == 0 {
			return token.Pos{}, false
		}
		last := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		n, i = last.node, last.i
	}
}

// The caller has already checked the tuple arity and the shared first slot.
func (m *machine) tupleCaseMatches(items []any, slots []ast.TupleMatchSlot) bool {
	for i := range slots {
		if !m.tupleSlotMatches(items[i], &slots[i]) {
			return false
		}
	}
	return true
}

func (m *machine) tupleSlotMatches(value any, slot *ast.TupleMatchSlot) bool {
	m.step(slot.Pattern.At)
	if slot.Wildcard {
		return true
	}
	if slot.Variant != nil {
		variant, ok := value.(*enumValue)
		return ok && variant == m.enumValues[slot.Variant]
	}
	// Scalar literal comparisons are strict. A non-scalar stored in a
	// slot is a miss, not an invocation of tuple/record ==.
	return value == slot.Literal
}

// Keep the same evaluation, storable-value checks and budget as evalArg's
// tuple branch, but write to storage local to matchValue until a binding needs it.
func (m *machine) evalMatchPair(f *frame, e *ast.Expr, out *[2]any) {
	m.step(e.At)
	m.nesting++
	defer func() { m.nesting-- }()
	if m.nesting > maxEvalNesting {
		m.fail(e.At, "expression evaluation limit exceeded")
	}
	m.fillTuple(f, e, out[:])
}
