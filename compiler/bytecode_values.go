//go:build nutria_experimental_vm && !js && !wasip1

// Copyright 2026 Naren Yellavula
// SPDX-License-Identifier: Apache-2.0 AND MIT
//
// Original VM code is Apache-2.0. Portions adapted from Nutria's interpreter
// retain their MIT notices and terms in the repository LICENSE.

package compiler

import (
	"github.com/nutria-lang/nutriac/ast"
	"github.com/nutria-lang/nutriac/token"
	"math"
)

type bcValueKind uint8

const (
	bcGeneric bcValueKind = iota
	bcInteger
	bcBoolean
)

// Only VM registers use this representation. All open-ended values and
// boundaries to existing builtins, calls, records and collections retain
// Nutria's existing dynamic values.
type bcValue struct {
	boxed  any
	number int64
	kind   bcValueKind
}
type bcOperator struct {
	text       string
	arithmetic intArithmeticOp
}

func packBC(v any) bcValue {
	switch x := v.(type) {
	case int64:
		return bcValue{kind: bcInteger, number: x}
	case bool:
		return bcBoolValue(x)
	default:
		return bcValue{boxed: v}
	}
}
func bcBoolValue(v bool) bcValue {
	if v {
		return bcValue{kind: bcBoolean, number: 1}
	}
	return bcValue{kind: bcBoolean}
}
func (v bcValue) value() any {
	switch v.kind {
	case bcInteger:
		return v.number
	case bcBoolean:
		return v.number != 0
	default:
		return v.boxed
	}
}
func (m *machine) bcCondition(at token.Pos, v bcValue) bool {
	if v.kind == bcBoolean {
		return v.number != 0
	}
	return m.boolean(at, v.value())
}
func (m *machine) binaryBytecode(at token.Pos, op bcOperator, a, b bcValue) bcValue {
	if a.kind == bcInteger && b.kind == bcInteger {
		x, y := a.number, b.number
		if op.arithmetic != intNotArithmetic {
			return bcValue{kind: bcInteger, number: m.intArithmetic(at, op.arithmetic, x, y)}
		}
		switch op.text {
		case "==":
			return bcBoolValue(x == y)
		case "!=":
			return bcBoolValue(x != y)
		case "<":
			return bcBoolValue(x < y)
		case "<=":
			return bcBoolValue(x <= y)
		case ">":
			return bcBoolValue(x > y)
		case ">=":
			return bcBoolValue(x >= y)
		case "&":
			return bcValue{kind: bcInteger, number: x & y}
		case "|":
			return bcValue{kind: bcInteger, number: x | y}
		case "^":
			return bcValue{kind: bcInteger, number: x ^ y}
		}
	}
	return packBC(m.binary(at, op.text, a.value(), b.value()))
}
func (m *machine) unaryBytecode(e *ast.Expr, v bcValue) bcValue {
	if v.kind == bcInteger {
		switch e.Text {
		case "+":
			return v
		case "-":
			if v.number == math.MinInt64 {
				m.fail(e.At, "integer overflow")
			}
			return bcValue{kind: bcInteger, number: -v.number}
		case "~":
			return bcValue{kind: bcInteger, number: ^v.number}
		}
	}
	return packBC(m.unaryValue(e, v.value()))
}
