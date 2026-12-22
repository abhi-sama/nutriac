//go:build nutria_experimental_typed_loop

package compiler

import "math"

// Use a separate driver to keep the measured range executor's machine code
// unchanged. Reuse the same fused bytecode and checked arithmetic; only the
// element load differs. Addition is the common reduction fast path.
func (p *loopFastPlan) executeList(v *[loopMaxRegisters]uint64, index int, items []any, kind loopType, budget int64) (int64, bool) {
	if len(p.code) == 0 || kind != loopInt && kind != loopFloat {
		return 0, false
	}
	left := budget
	indexSlot := uint8(index)
	for _, constant := range p.constants {
		v[constant.dst] = constant.bits
	}
	for _, item := range items {
		// Recheck the preflight classification defensively; no coercion.
		if kind == loopInt {
			value, ok := item.(int64)
			if !ok {
				return 0, false
			}
			v[indexSlot] = uint64(value)
		} else {
			value, ok := item.(float64)
			if !ok || math.IsNaN(value) || math.IsInf(value, 0) {
				return 0, false
			}
			v[indexSlot] = math.Float64bits(value)
		}
		for pc := 0; pc < len(p.code); {
			op := p.code[pc]
			pc++
			switch op.op {
			case fastCharge:
				if left < int64(op.steps) {
					return 0, false
				}
				left -= int64(op.steps)
			case fastCopy:
				v[op.dst] = v[op.a]
			case fastJump:
				pc = int(op.target)
			case fastBranch:
				if v[op.a] == 0 {
					pc = int(op.target)
				}
			case fastCompareBranch:
				if !fastLoopCompare(loopFastOp(op.dst), v[op.a], v[op.b]) {
					pc = int(op.target)
				}
			case fastIntAdd:
				result, ok := addInt(int64(v[op.a]), int64(v[op.b]))
				if !ok {
					return 0, false
				}
				v[op.dst] = uint64(result)
			case fastFloatAdd:
				result := math.Float64frombits(v[op.a]) + math.Float64frombits(v[op.b])
				if math.IsInf(result, 0) || math.IsNaN(result) {
					return 0, false
				}
				v[op.dst] = math.Float64bits(result)
			case fastIntSub, fastIntMul, fastIntDiv, fastIntMod:
				result, ok := loopArithmetic(loopAdd+loopOp(op.op-fastIntAdd), loopInt, v[op.a], v[op.b])
				if !ok {
					return 0, false
				}
				v[op.dst] = result
			case fastFloatSub, fastFloatMul, fastFloatDiv:
				result, ok := loopArithmetic(loopAdd+loopOp(op.op-fastFloatAdd), loopFloat, v[op.a], v[op.b])
				if !ok {
					return 0, false
				}
				v[op.dst] = result
			case fastIntEq, fastIntNe, fastIntLt, fastIntLe, fastIntGt, fastIntGe, fastFloatEq, fastFloatNe, fastFloatLt, fastFloatLe, fastFloatGt, fastFloatGe:
				v[op.dst] = loopBoolBits(fastLoopCompare(op.op, v[op.a], v[op.b]))
			default:
				return 0, false
			}
		}
	}
	return budget - left, true
}
