//go:build !nutria_experimental_typed_loop || nutria_experimental_parallel

// Copyright 2026 Naren Yellavula
// SPDX-License-Identifier: Apache-2.0

package compiler

import (
	"math"

	"github.com/nutria-lang/nutriac/ast"
)

// Conditional transforms reuse the typed loop lowerer and fused branch
// instructions. Only forward conditional control flow and scalar returns are
// eligible; every reachable path must explicitly return the same kind.
type conditionalReturns struct {
	result int
	kind   loopType
	jumps  []int
}

func (r *conditionalReturns) block(l *loopLowerer, f *frame, body []ast.Stmt, depth int) bool {
	if depth > 16 {
		l.bad = true
		return false
	}
	for i, s := range body {
		if l.bad {
			return false
		}
		l.tick() // the original statement charge
		switch s.Kind {
		case "ret":
			if s.Value == nil || i != len(body)-1 {
				l.bad = true
				return false
			}
			value, kind := l.expression(f, s.Value, 1)
			if l.bad || kind == 0 || r.kind != 0 && r.kind != kind {
				l.bad = true
				return false
			}
			r.kind = kind
			l.emit(loopInstruction{op: loopCopy, dst: r.result, a: value})
			r.jumps = append(r.jumps, l.emit(loopInstruction{op: loopJump}))
			return !l.bad
		case "if":
			condition, kind := l.expression(f, s.Value, 1)
			if l.bad || kind != loopBool {
				l.bad = true
				return false
			}
			branch := l.emit(loopInstruction{op: loopBranch, a: condition})
			thenReturns := r.block(l, f, s.Body, depth+1)
			if l.bad {
				return false
			}
			var elseReturns bool
			if len(s.Else) != 0 {
				skip := l.emit(loopInstruction{op: loopJump})
				l.plan.code[branch].dst = len(l.plan.code)
				elseReturns = r.block(l, f, s.Else, depth+1)
				l.plan.code[skip].dst = len(l.plan.code)
			} else {
				l.plan.code[branch].dst = len(l.plan.code)
			}
			if l.bad {
				return false
			}
			if thenReturns && elseReturns {
				if i != len(body)-1 {
					l.bad = true
				}
				return !l.bad
			}
		default:
			l.bad = true
			return false
		}
	}
	return false
}

// All branches in an accepted callback point forward. Compute the
// shortest and longest logical charge over complete paths, not an average
// or the sum of mutually exclusive branches. A conservative upper bound
// permits bounded speculation without changing error or budget ordering.
func conditionalPathCosts(code []loopFastInstruction) (int, int, bool) {
	if len(code) == 0 || len(code) > 512 {
		return 0, 0, false
	}
	type costs struct{ low, high int }
	var bounds [513]costs
	for i := len(code) - 1; i >= 0; i-- {
		next := bounds[i+1]
		op := code[i]
		switch op.op {
		case fastCharge:
			next.low += int(op.steps)
			next.high += int(op.steps)
		case fastJump, fastBranch, fastCompareBranch:
			target := int(op.target)
			if target <= i || target > len(code) {
				return 0, 0, false
			}
			b := bounds[target]
			if op.op == fastJump {
				next = b
			} else {
				next.low = min(next.low, b.low)
				next.high = max(next.high, b.high)
			}
		}
		bounds[i] = next
	}
	low, high := bounds[0].low, bounds[0].high
	return low, high, low > 0 && high <= 512
}

// Constants are initialized once per chunk; lowering assigns fresh
// temporaries and every successful path writes the return slot. The caller
// admitted the maximum path charge before speculation, so accumulate only
// the charge for blocks actually visited.
func conditionalTransformItem(code []loopFastInstruction, regs *[loopMaxRegisters]uint64) (int, bool) {
	steps := 0
	for pc := 0; pc < len(code); {
		op := code[pc]
		pc++
		switch op.op {
		case fastCharge:
			steps += int(op.steps)
		case fastCopy:
			regs[op.dst] = regs[op.a]
		case fastJump:
			pc = int(op.target)
		case fastBranch:
			if regs[op.a] == 0 {
				pc = int(op.target)
			}
		case fastCompareBranch:
			if !fastLoopCompare(loopFastOp(op.dst), regs[op.a], regs[op.b]) {
				pc = int(op.target)
			}
		default:
			var arithmetic loopOp
			var k loopType
			switch {
			case op.op >= fastIntAdd && op.op <= fastIntGe:
				arithmetic = loopAdd + loopOp(op.op-fastIntAdd)
				k = loopInt
			case op.op >= fastFloatAdd && op.op <= fastFloatDiv:
				arithmetic = loopAdd + loopOp(op.op-fastFloatAdd)
				k = loopFloat
			case op.op >= fastFloatEq && op.op <= fastFloatGe:
				arithmetic = loopEq + loopOp(op.op-fastFloatEq)
				k = loopFloat
			default:
				return 0, false
			}
			v, ok := loopArithmetic(arithmetic, k, regs[op.a], regs[op.b])
			if !ok {
				return 0, false
			}
			regs[op.dst] = v
		}
	}
	return steps, true
}

func (p *typedTransformPlan) conditionalChunk(items []any, out []any, selected []bool) (int, int, bool) {
	var regs [loopMaxRegisters]uint64
	count, steps := 0, 0
	for _, c := range p.fast.constants {
		regs[c.dst] = c.bits
	}
	for i, item := range items {
		kind, bits := loopScalar(item)
		if kind != p.input {
			return 0, 0, false
		}
		regs[0] = bits
		used, ok := conditionalTransformItem(p.fast.code, &regs)
		if !ok {
			return 0, 0, false
		}
		steps += used
		switch p.output {
		case loopInt:
			out[i] = int64(regs[p.result])
		case loopFloat:
			out[i] = math.Float64frombits(regs[p.result])
		case loopBool:
			keep := regs[p.result] != 0
			if selected != nil {
				selected[i] = keep
				if keep {
					count++
				}
			} else {
				out[i] = keep
			}
		default:
			return 0, 0, false
		}
	}
	return count, steps, true
}

// Cold conditional lowering is materially more expensive than straight-line
// planning. Keep its admission threshold independent of the eight-item
// straight-line minimum; reject before allocating a conditional plan.
const conditionalTransformMinItems = 64
