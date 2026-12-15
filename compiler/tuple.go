package compiler

import (
	"strconv"

	"github.com/nutria-lang/nutriac/ast"
	"github.com/nutria-lang/nutriac/token"
)

// Only construction writes items. A slot can refer to a mutable collection.
type tupleValue struct {
	items []any
}

func newTupleValue(n int) *tupleValue {
	// Pairs are common. Keep a pair and its storage in one allocation.
	if n == 2 {
		pair := &struct {
			tupleValue
			inline [2]any
		}{}
		pair.items = pair.inline[:]
		return &pair.tupleValue
	}
	return &tupleValue{items: make([]any, n)}
}

func (m *machine) constructTuple(f *frame, e *ast.Expr) *tupleValue {
	out := newTupleValue(len(e.Args))
	m.fillTuple(f, e, out.items)
	return out
}

func (m *machine) fillTuple(f *frame, e *ast.Expr, items []any) {
	for i, item := range e.Args {
		v := m.eval(f, item)
		m.requireStorable(item.At, v)
		items[i] = v
	}
}

func (m *machine) unpackTuple(f *frame, s ast.Stmt) {
	value := m.eval(f, s.Value)
	tuple, ok := value.(*tupleValue)
	if !ok {
		m.fail(s.At, "tuple unpacking expects a Tuple, got %s", typeName(value))
	}
	if len(tuple.items) != len(s.Names) {
		m.fail(s.At, "tuple unpacking expects %d slots, got %d", len(s.Names), len(tuple.items))
	}
	// Check type, arity, and budget before introducing any bindings.
	m.charge(s.At, len(s.Names))
	for i, name := range s.Names {
		f.declare(name.Text, tuple.items[i])
	}
}

func (m *machine) equalTuple(at token.Pos, a, b *tupleValue, depth int) (eq bool, invalid string) {
	if depth >= 128 {
		m.fail(at, "tuple equality nesting limit exceeded")
	}
	if len(a.items) != len(b.items) {
		return false, ""
	}
	eq = true
	for i, x := range a.items {
		m.step(at)
		y := b.items[i]
		if !comparableRecordField(x) || !comparableRecordField(y) {
			return false, tupleSlot(i)
		}
		if incompatibleEnums(x, y) {
			return false, tupleSlot(i)
		}
		switch child := x.(type) {
		case *tupleValue:
			if other, ok := y.(*tupleValue); ok {
				same, path := m.equalTuple(at, child, other, depth+1)
				if path != "" {
					return false, tupleSlot(i) + path
				}
				eq = eq && same
			} else {
				eq = false
			}
		case *recordValue:
			if other, ok := y.(*recordValue); ok && child.kind == other.kind {
				same, path := m.equalRecord(at, child, other, depth+1)
				if path != "" {
					return false, tupleSlot(i) + "." + path
				}
				eq = eq && same
			} else {
				eq = false
			}
		default:
			eq = eq && x == y
		}
	}
	return eq, ""
}

func tupleSlot(i int) string { return "[" + strconv.Itoa(i) + "]" }
