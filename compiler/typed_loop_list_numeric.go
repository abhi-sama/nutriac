//go:build nutria_experimental_numeric_storage

package compiler

import "math"

// The raw driver has the same checked instruction semantics as executeList.
func (p *loopFastPlan) executeRawList(v *[loopMaxRegisters]uint64, index int, items []uint64, kind loopType, budget int64) (int64, bool) {
	if len(p.code) == 0 || kind != loopInt && kind != loopFloat {
		return 0, false
	}
	indexSlot := uint8(index)
	left := budget
	for _, constant := range p.constants {
		v[constant.dst] = constant.bits
	}
	for _, bits := range items {
		v[indexSlot] = bits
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

func executeRawListSum(v *[loopMaxRegisters]uint64, sum loopFastInstruction, items []uint64, budget int64) (int64, bool) {
	// Division first, so multiplication cannot overflow. If the entire
	// loop cannot fit, replay the interpreter for the exact first error.
	if budget < 0 || int64(len(items)) > budget/int64(sum.steps) {
		return 0, false
	}
	if sum.op == fastIntAdd {
		total := int64(v[sum.dst])
		for _, item := range items {
			var ok bool
			total, ok = addInt(total, int64(item))
			if !ok {
				return 0, false
			}
		}
		v[sum.dst] = uint64(total)
	} else {
		total := math.Float64frombits(v[sum.dst])
		for _, item := range items {
			x := math.Float64frombits(item)
			// Preserve original operand order and round after every add.
			if sum.a == sum.dst {
				total += x
			} else {
				total = x + total
			}
			if math.IsInf(total, 0) || math.IsNaN(total) {
				return 0, false
			}
		}
		v[sum.dst] = math.Float64bits(total)
	}
	return int64(len(items)) * int64(sum.steps), true
}
