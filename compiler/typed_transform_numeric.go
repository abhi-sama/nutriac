//go:build nutria_experimental_numeric_storage && (!nutria_experimental_typed_loop || nutria_experimental_parallel)

package compiler

import (
	"github.com/nutria-lang/nutriac/token"
	"math"
	"sync"
)

// Reuse the scalar checked arithmetic and conditional instructions. Each
// worker owns a disjoint output range and a private register array. Raw
// output remains speculative until the existing transform commits it.
func (p *typedTransformPlan) compactChunk(items []any, rawIn, rawOut []uint64, out []any, selected []bool, start, end int) (int, int, bool) {
	var regs [loopMaxRegisters]uint64
	for _, c := range p.fast.constants {
		regs[c.dst] = c.bits
	}
	// A single comparison cannot fail for a proved homogeneous input.
	// Select the comparison loop once per chunk, avoiding per-item
	// storage checks and generic arithmetic dispatch. Register 0 is the
	// input; any other operands are constants already hoisted by lowering.
	if rawIn != nil && selected != nil && !p.conditional && len(p.fast.code) == 2 {
		op := p.fast.code[1]
		if op.dst == p.result && (op.op >= fastIntEq && op.op <= fastIntGe ||
			op.op >= fastFloatEq && op.op <= fastFloatGe) {
			count := 0
			for i := start; i < end; i++ {
				regs[0] = rawIn[i]
				keep := fastLoopCompare(op.op, regs[op.a], regs[op.b])
				selected[i] = keep
				if keep {
					count++
				}
			}
			return count, (end - start) * int(p.maxSteps), true
		}
	}
	count, steps := 0, 0
	for i := start; i < end; i++ {
		if rawIn != nil {
			regs[0] = rawIn[i]
		} else {
			k, bits := loopScalar(items[i])
			if k != p.input {
				return 0, 0, false
			}
			regs[0] = bits
		}
		if p.conditional {
			used, ok := conditionalTransformItem(p.fast.code, &regs)
			if !ok {
				return 0, 0, false
			}
			steps += used
		} else {
			for _, op := range p.fast.code[1:] {
				var arithmetic loopOp
				var kind loopType
				switch {
				case op.op >= fastIntAdd && op.op <= fastIntGe:
					arithmetic = loopAdd + loopOp(op.op-fastIntAdd)
					kind = loopInt
				case op.op >= fastFloatAdd && op.op <= fastFloatDiv:
					arithmetic = loopAdd + loopOp(op.op-fastFloatAdd)
					kind = loopFloat
				case op.op >= fastFloatEq && op.op <= fastFloatGe:
					arithmetic = loopEq + loopOp(op.op-fastFloatEq)
					kind = loopFloat
				default:
					return 0, 0, false
				}
				v, ok := loopArithmetic(arithmetic, kind, regs[op.a], regs[op.b])
				if !ok {
					return 0, 0, false
				}
				regs[op.dst] = v
			}
		}
		if rawOut != nil {
			rawOut[i] = regs[p.result]
		} else {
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
	}
	if !p.conditional {
		steps = (end - start) * int(p.maxSteps)
	}
	return count, steps, true
}

func (m *machine) compactTypedTransform(at token.Pos, xs *list, fn *function, p *typedTransformPlan, filter, parallel bool) (*list, bool) {
	var items []any
	var rawIn, rawOut []uint64
	if numericStorageEnabled {
		if raw := xs.rawNumbers(); raw != nil {
			if raw.kind != p.input {
				return nil, false
			}
			rawIn = raw.bits
		} else {
			items = xs.boxedView()
		}
		if !filter && xs.length() >= numericListMinItems && (p.output == loopInt || p.output == loopFloat) {
			rawOut = make([]uint64, xs.length())
		}
	} else {
		items = xs.boxedView()
	}
	var out []any
	var selected []bool
	if filter {
		selected = make([]bool, xs.length())
	} else if rawOut == nil {
		out = make([]any, xs.length())
	}
	count, steps, ok := 0, 0, true
	workers := 0
	if parallel {
		workers = m.parallelWorkerCount(xs.length(), int(p.minSteps), filter)
	}
	if workers != 0 {
		m.parallelRuns++
		var wg sync.WaitGroup
		var success [8]bool
		var counts, used [8]int
		for i := 0; i < workers; i++ {
			start, end := xs.length()*i/workers, xs.length()*(i+1)/workers
			wg.Add(1)
			go func(i, start, end int) {
				defer wg.Done()
				counts[i], used[i], success[i] = p.compactChunk(items, rawIn, rawOut, out, selected, start, end)
			}(i, start, end)
		}
		wg.Wait()
		for i := 0; i < workers; i++ {
			ok = ok && success[i]
			count += counts[i]
			steps += used[i]
		}
	} else {
		count, steps, ok = p.compactChunk(items, rawIn, rawOut, out, selected, 0, xs.length())
	}
	if !ok {
		// No speculative steps or values have been published. Replay only
		// the serial oracle, avoiding a second speculative parallel pass.
		m.typedTransformFallbacks++
		if parallel {
			m.parallelReplays++
			return m.replayTransform(at, xs, fn, filter), true
		}
		return m.seqTransform(at, xs, fn, filter, false), true
	}
	m.charge(at, steps)
	m.typedTransformHits++
	if filter {
		return filterResult(xs, selected, count), true
	}
	if numericStorageEnabled && rawOut != nil {
		return newNumericList(p.output, rawOut), true
	}
	return &list{boxed: out}, true
}
