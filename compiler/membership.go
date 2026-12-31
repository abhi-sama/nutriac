package compiler

import (
	"strings"

	"github.com/nutria-lang/nutriac/ast"
	"github.com/nutria-lang/nutriac/token"
)

// Keep membership-specific evaluation off the existing expression switch.
//
//go:noinline
func (m *machine) evalMembership(f *frame, e *ast.Expr) bool {
	m.nesting++
	defer func() { m.nesting-- }()
	a := m.eval(f, e.Args[0])
	b := m.eval(f, e.Args[1])
	return m.membership(e, a, b) != (e.Text == "!in")
}

// membership reports errors at the offending operand, but equality errors
// retain the same comparison diagnostics as an ordinary == operation. Keep it
// out of its callers for release size.
//
//go:noinline
func membershipError(e *ast.Expr, message string) *token.Diagnostic {
	return &token.Diagnostic{At: e.At, Range: e.Range, Code: token.InvalidValueType, Message: message}
}

func (m *machine) membership(e *ast.Expr, needle, container any) bool {
	at := e.At
	switch v := container.(type) {
	case *list:
		n, intNeedle := needle.(int64)
		for i := 0; i < v.length(); i++ {
			m.step(at)
			item := v.item(i)
			// Only identical Int kinds bypass the reference equality path.
			// Mixed kinds may fail (e.g. comparing a Timestamp).
			if intNeedle {
				if x, ok := item.(int64); ok {
					if x == n {
						return true
					}
					continue
				}
			}
			if m.binary(at, "==", needle, item).(bool) {
				return true
			}
		}
	case *tupleValue:
		for _, item := range v.items {
			m.step(at)
			if m.binary(at, "==", needle, item).(bool) {
				return true
			}
		}
	case *ordered:
		switch needle.(type) {
		case string, int64, bool:
		default:
			panic(membershipError(e.Args[0], "dictionary keys and set elements must be strings, integers, or booleans"))
		}
		if v.set {
			m.step(at)
		}
		_, found := v.items[needle]
		return found
	case string:
		s, ok := needle.(string)
		if !ok {
			panic(membershipError(e.Args[0], "String membership requires a String"))
		}
		if len(s) > sourceLimit {
			panic(membershipError(e.Args[0], "input and pattern must each be at most 1 MiB"))
		}
		if len(v) > sourceLimit {
			panic(membershipError(e.Args[1], "input and pattern must each be at most 1 MiB"))
		}
		if len(s) == 0 {
			return true
		}
		if len(s) > len(v) {
			return false
		}
		m.charge(at, (len(v)+15)/16)
		return strings.Contains(v, s)
	case interval:
		i, ok := needle.(int64)
		if !ok {
			panic(membershipError(e.Args[0], "range membership requires an Int"))
		}
		m.step(at)
		// Unsigned differences represent the exact nonnegative distance,
		// even when the endpoints straddle the signed Int limits.
		if v.step > 0 {
			return i >= v.start && i <= v.end && (uint64(i)-uint64(v.start))%uint64(v.step) == 0
		}
		return i <= v.start && i >= v.end && (uint64(v.start)-uint64(i))%(0-uint64(v.step)) == 0
	case halfOpenInterval:
		i, ok := needle.(int64)
		if !ok {
			panic(membershipError(e.Args[0], "range membership requires an Int"))
		}
		m.step(at)
		return i >= v.start && i < v.end
	default:
		panic(membershipError(e.Args[1], "membership expects a List, Tuple, Set, Dict, String, or range"))
	}
	return false
}

func (m *machine) checkMembership(e *ast.Expr, proof func(*ast.Expr) nominalProof) string {
	if e.Kind != "membership" {
		// Validate at construction, even when a range is stored.
		for _, item := range e.Args {
			if k := proof(item).label(); k != "" && k != "Int" {
				m.report(membershipError(item, "range values must be integers"))
				break
			}
		}
		return "range"
	}
	left, right := e.Args[0], e.Args[1]
	a, b := proof(left).label(), proof(right).label()
	switch b {
	case "", "List", "Tuple":
	case "String":
		if a != "" && a != "String" {
			m.report(membershipError(left, "String membership requires a String"))
		}
	case "range":
		if a != "" && a != "Int" {
			m.report(membershipError(left, "range membership requires an Int"))
		}
	case "Dict", "Set":
		if a != "" && a != "String" && a != "Int" && a != "Bool" {
			m.report(membershipError(left, "dictionary keys and set elements must be strings, integers, or booleans"))
		}
	default:
		m.report(membershipError(right, "membership expects a List, Tuple, Set, Dict, String, or range"))
	}
	return "Bool"
}
