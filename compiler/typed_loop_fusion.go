//go:build nutria_experimental_typed_loop

package compiler

import "math"

// The backend-neutral IR is unchanged. The Go executor compacts it once into
// typed, eight-byte instructions. LLVM continues to consume the original IR.
type loopFastOp byte

const (
	fastCharge loopFastOp = iota
	fastCopy
	fastBranch
	fastJump
	fastIntAdd
	fastIntSub
	fastIntMul
	fastIntDiv
	fastIntMod
	fastIntEq
	fastIntNe
	fastIntLt
	fastIntLe
	fastIntGt
	fastIntGe
	fastFloatAdd
	fastFloatSub
	fastFloatMul
	fastFloatDiv
	fastFloatEq
	fastFloatNe
	fastFloatLt
	fastFloatLe
	fastFloatGt
	fastFloatGe
	fastCompareBranch
)

type loopFastInstruction struct {
	op        loopFastOp
	dst, a, b uint8
	target    uint16
	steps     uint16
}

type loopFastConstant struct {
	dst  uint8
	bits uint64
}

type loopFastPlan struct {
	code      []loopFastInstruction
	constants []loopFastConstant
}

func fastArithmeticOp(op loopOp, kind loopType) loopFastOp {
	if kind != loopFloat {
		// Boolean equality and inequality are the same bitwise comparisons.
		return fastIntAdd + loopFastOp(op-loopAdd)
	}
	if op <= loopDiv {
		return fastFloatAdd + loopFastOp(op-loopAdd)
	}
	return fastFloatEq + loopFastOp(op-loopEq)
}

func isLoopArithmetic(op loopOp) bool { return op >= loopAdd && op <= loopGe }

// Charge a block once, hoist immutable literal registers to the run entry,
// fuse temporary arithmetic/copy and comparison/branch pairs. Every block
// executes the same number of original ticks as before. On budget or arithmetic
// failure we discard speculative state and replay the interpreter, so even
// when the precharge fails earlier, the original first diagnostic wins.
func fuseLoopPlan(p *loopPlan) loopFastPlan {
	var fast loopFastPlan
	code := p.code
	leaders := make([]bool, len(code)+1)
	leaders[0], leaders[len(code)] = true, true
	var uses [loopMaxRegisters]int
	for pc, op := range code {
		switch op.op {
		case loopBranch:
			uses[op.a]++
			leaders[op.dst], leaders[pc+1] = true, true
		case loopJump:
			leaders[op.dst], leaders[pc+1] = true, true
		case loopCopy:
			uses[op.a]++
		case loopConst:
			// Literal destinations are fresh temporaries, never assignment targets.
			fast.constants = append(fast.constants, loopFastConstant{uint8(op.dst), op.bits})
		default:
			if isLoopArithmetic(op.op) {
				uses[op.a]++
				uses[op.b]++
			}
		}
	}
	remap := make([]int, len(code)+1)
	for first := 0; first < len(code); {
		last := first + 1
		for !leaders[last] {
			last++
		}
		remap[first] = len(fast.code)
		var steps uint16
		for _, op := range code[first:last] {
			if op.op == loopTick {
				steps++
			}
		}
		if steps != 0 {
			fast.code = append(fast.code, loopFastInstruction{op: fastCharge, steps: steps})
		}
		for pc := first; pc < last; pc++ {
			op := code[pc]
			switch op.op {
			case loopTick, loopConst:
				continue
			case loopCopy:
				fast.code = append(fast.code, loopFastInstruction{op: fastCopy, dst: uint8(op.dst), a: uint8(op.a)})
			case loopBranch:
				fast.code = append(fast.code, loopFastInstruction{op: fastBranch, a: uint8(op.a), target: uint16(op.dst)})
			case loopJump:
				fast.code = append(fast.code, loopFastInstruction{op: fastJump, target: uint16(op.dst)})
			default:
				if !isLoopArithmetic(op.op) {
					return loopFastPlan{}
				}
				in := loopFastInstruction{op: fastArithmeticOp(op.op, op.kind), dst: uint8(op.dst), a: uint8(op.a), b: uint8(op.b)}
				// Lowering allocates unique arithmetic result temporaries.
				// Only discard one after proving its sole remaining use.
				if pc+1 < last && uses[op.dst] == 1 {
					next := code[pc+1]
					if next.op == loopCopy && next.a == op.dst {
						in.dst = uint8(next.dst)
						pc++
					} else if op.op >= loopEq && op.op <= loopGe && next.op == loopBranch && next.a == op.dst {
						in.dst = uint8(in.op) // encode which comparison controls this branch
						in.op = fastCompareBranch
						in.target = uint16(next.dst)
						pc++
					}
				}
				fast.code = append(fast.code, in)
			}
		}
		first = last
	}
	remap[len(code)] = len(fast.code)
	for i := range fast.code {
		switch fast.code[i].op {
		case fastJump, fastBranch, fastCompareBranch:
			fast.code[i].target = uint16(remap[fast.code[i].target])
		}
	}
	return fast
}

func loopBoolBits(value bool) uint64 {
	if value {
		return 1
	}
	return 0
}

// Same comparison semantics for value-producing operations and fused branches.
func fastLoopCompare(op loopFastOp, a, b uint64) bool {
	if op >= fastFloatEq {
		x, y := math.Float64frombits(a), math.Float64frombits(b)
		switch op {
		case fastFloatEq:
			return x == y
		case fastFloatNe:
			return x != y
		case fastFloatLt:
			return x < y
		case fastFloatLe:
			return x <= y
		case fastFloatGt:
			return x > y
		case fastFloatGe:
			return x >= y
		}
	}
	x, y := int64(a), int64(b)
	switch op {
	case fastIntEq:
		return x == y
	case fastIntNe:
		return x != y
	case fastIntLt:
		return x < y
	case fastIntLe:
		return x <= y
	case fastIntGt:
		return x > y
	case fastIntGe:
		return x >= y
	}
	return false
}

// All indices fit uint8 because lowering rejects >256 registers; the packed
// index type lets the Go compiler prove register bounds statically.
func (p *loopFastPlan) execute(v *[loopMaxRegisters]uint64, index int, start, end int64, inclusive bool, budget int64) (int64, bool) {
	if len(p.code) == 0 {
		return 0, false
	}
	left := budget
	indexSlot := uint8(index)
	for _, constant := range p.constants {
		v[constant.dst] = constant.bits
	}
	for i := start; i < end || inclusive && i == end; i++ {
		v[indexSlot] = uint64(i)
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
				x, ok := addInt(int64(v[op.a]), int64(v[op.b]))
				if !ok {
					return 0, false
				}
				v[op.dst] = uint64(x)
			case fastIntSub:
				x, y := int64(v[op.a]), int64(v[op.b])
				if y > 0 && x < math.MinInt64+y || y < 0 && x > math.MaxInt64+y {
					return 0, false
				}
				v[op.dst] = uint64(x - y)
			case fastIntMul:
				x, y := int64(v[op.a]), int64(v[op.b])
				if x == 0 || y == 0 {
					v[op.dst] = 0
					break
				}
				if x == math.MinInt64 && y == -1 || y == math.MinInt64 && x == -1 {
					return 0, false
				}
				z := x * y
				if z/y != x {
					return 0, false
				}
				v[op.dst] = uint64(z)
			case fastIntDiv:
				x, y := int64(v[op.a]), int64(v[op.b])
				if y == 0 || x == math.MinInt64 && y == -1 {
					return 0, false
				}
				v[op.dst] = uint64(x / y)
			case fastIntMod:
				x, y := int64(v[op.a]), int64(v[op.b])
				if y == 0 {
					return 0, false
				}
				v[op.dst] = uint64(x % y)
			case fastFloatAdd, fastFloatSub, fastFloatMul, fastFloatDiv:
				x, y := math.Float64frombits(v[op.a]), math.Float64frombits(v[op.b])
				var z float64
				switch op.op {
				case fastFloatAdd:
					z = x + y
				case fastFloatSub:
					z = x - y
				case fastFloatMul:
					z = x * y
				case fastFloatDiv:
					if y == 0 {
						return 0, false
					}
					z = x / y
				}
				if math.IsNaN(z) || math.IsInf(z, 0) {
					return 0, false
				}
				v[op.dst] = math.Float64bits(z)
			case fastIntEq, fastIntNe, fastIntLt, fastIntLe, fastIntGt, fastIntGe,
				fastFloatEq, fastFloatNe, fastFloatLt, fastFloatLe, fastFloatGt, fastFloatGe:
				v[op.dst] = loopBoolBits(fastLoopCompare(op.op, v[op.a], v[op.b]))
			default:
				return 0, false
			}
		}
		if i == end {
			break
		}
	}
	return budget - left, true
}
