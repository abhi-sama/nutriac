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
	indexSlot := uint8(index)
	if sum, ok := p.listSum(indexSlot, kind); ok {
		return executeListSum(v, sum, items, budget)
	}
	left := budget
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

// Recognize only a complete two-instruction reduction, not a matching
// subsequence: one fixed step charge and one typed accumulator update.
// Literal registers, branches, extra writes, or a different operation
// stay on the existing executor.
func (p *loopFastPlan) listSum(index uint8, kind loopType) (loopFastInstruction, bool) {
	if len(p.code) != 2 || len(p.constants) != 0 || p.code[0].op != fastCharge || p.code[0].steps == 0 {
		return loopFastInstruction{}, false
	}
	sum := p.code[1]
	if (kind == loopInt && sum.op != fastIntAdd) || (kind == loopFloat && sum.op != fastFloatAdd) {
		return loopFastInstruction{}, false
	}
	if sum.dst == index || !(sum.a == sum.dst && sum.b == index || sum.b == sum.dst && sum.a == index) {
		return loopFastInstruction{}, false
	}
	sum.steps = p.code[0].steps
	return sum, true
}

func executeListSum(v *[loopMaxRegisters]uint64, sum loopFastInstruction, items []any, budget int64) (int64, bool) {
	// Division first, so multiplication cannot overflow. If the entire
	// loop cannot fit, replay the interpreter for the exact first error.
	if budget < 0 || int64(len(items)) > budget/int64(sum.steps) {
		return 0, false
	}
	if sum.op == fastIntAdd {
		total := int64(v[sum.dst])
		for _, item := range items {
			x, ok := item.(int64)
			if !ok {
				return 0, false
			}
			total, ok = addInt(total, x)
			if !ok {
				return 0, false
			}
		}
		v[sum.dst] = uint64(total)
	} else {
		total := math.Float64frombits(v[sum.dst])
		for _, item := range items {
			x, ok := item.(float64)
			if !ok {
				return 0, false
			}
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
