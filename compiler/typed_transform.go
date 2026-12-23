//go:build !nutria_experimental_typed_loop || nutria_experimental_parallel

package compiler

import (
	"math"
	"sync"

	"github.com/nutria-lang/nutriac/token"
)

// First slice: one straight-line, scalar return expression without calls,
// captures, local bindings or branches. Reuse the existing typed IR and its
// checked arithmetic; each transform lowers its callback once. All output is
// speculative until every item succeeds. No worker executes Nutria code.
type typedTransformPlan struct {
	fast          loopFastPlan
	input, output loopType
	result        uint8
	steps         int
}

func typedTransformContract(kind loopType) string {
	switch kind {
	case loopInt:
		return "Int"
	case loopFloat:
		return "Float"
	case loopBool:
		return "Bool"
	}
	return ""
}

func lowerTypedTransform(fn *function, first any, filter bool) *typedTransformPlan {
	if fn.anonymous || len(fn.captured) != 0 || len(fn.decl.Params) != 1 || fn.decl.Receiver.Text != "" || len(fn.decl.Body) != 1 {
		return nil
	}
	ret := fn.decl.Body[0]
	if ret.Kind != "ret" || ret.Value == nil || fn.decl.Params[0].Text == "_" {
		return nil
	}
	kind, _ := loopScalar(first)
	if kind != loopInt && kind != loopFloat {
		return nil
	}
	for _, c := range fn.contracts {
		if c.slot != 0 || c.enum != nil || c.record != nil || c.timestamp || c.kind != typedTransformContract(kind) {
			return nil
		}
	}
	f := frame{fn: fn}
	f.params[0] = first
	p := &loopPlan{iteratorKind: kind}
	l := loopLowerer{plan: p, frame: &f, names: map[string]int{}, kinds: map[int]loopType{}, iterator: fn.decl.Params[0].Text}
	p.index = l.register(kind)
	l.names[l.iterator] = p.index
	// transformItem and the return statement each charge a step, then
	// every expression node charges one as in the ordinary evaluator.
	l.tick()
	l.tick()
	result, outKind := l.expression(ret.Value, 1)
	if l.bad || len(p.slots) != 0 || outKind == 0 || filter && outKind != loopBool {
		return nil
	}
	if fn.decl.Return != nil && (fn.returnEnum != nil || fn.returnRecord != nil || fn.returnTimestamp || fn.decl.Return.Type.Text != typedTransformContract(outKind)) {
		return nil
	}
	fast := fuseLoopPlan(p)
	if len(fast.code) == 0 || fast.code[0].op != fastCharge {
		return nil
	}
	for _, op := range fast.code[1:] {
		if op.op < fastIntAdd || op.op > fastFloatGe {
			return nil
		}
	}
	return &typedTransformPlan{fast: fast, input: kind, output: outKind, result: uint8(result), steps: int(fast.code[0].steps)}
}

func (p *typedTransformPlan) chunk(items []any, out []any, selected []bool) (int, bool) {
	count := 0
	var regs [loopMaxRegisters]uint64
	for _, c := range p.fast.constants {
		regs[c.dst] = c.bits
	}
	for i, item := range items {
		kind, bits := loopScalar(item)
		if kind != p.input {
			return 0, false
		}
		regs[0] = bits
		for _, op := range p.fast.code[1:] {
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
			return 0, false
		}
	}
	return count, true
}

// Cold plan construction loses for 1–4 items on the calibrated workloads;
// eight is the measured conservative crossover. No plan cache is needed.
const typedTransformMinItems = 8

func (m *machine) typedTransformEnabled(items int) bool {
	return !m.typedTransformDisabled && m.embedded == nil && m.loaded != nil && !m.parallelWorker && items >= typedTransformMinItems
}

func (m *machine) tryTypedTransform(at token.Pos, xs *list, fn *function, filter, parallel bool) (*list, bool) {
	if !m.typedTransformEnabled(len(xs.items)) || m.embedded != nil || m.calls >= 128 || m.nesting >= maxEvalNesting-32 {
		return nil, false
	}
	p := lowerTypedTransform(fn, xs.items[0], filter)
	if p == nil {
		return nil, false
	}
	remaining := DefaultRunSteps + m.stepBudgetDelta - m.steps
	// All supported callbacks have a fixed cost. Check the entire logical
	// budget first (division avoids overflow), then charge once on success.
	// A known insufficient budget must not start another speculative
	// (interpreted) parallel execution. Preserve precise source diagnostics
	// and billed steps by entering the guarded sequential oracle directly.
	if p.steps <= 0 || remaining < 0 || len(xs.items) > remaining/p.steps {
		if parallel {
			return m.replayTransform(at, xs, fn, filter), true
		}
		return nil, false
	}
	var out []any
	var selected []bool
	if filter {
		selected = make([]bool, len(xs.items))
	} else {
		out = make([]any, len(xs.items))
	}
	count, ok := 0, true
	workers := 0
	if parallel {
		workers = m.parallelWorkerCount(len(xs.items), p.steps, filter)
	}
	if workers != 0 {
		m.parallelRuns++
		var wg sync.WaitGroup
		var success [8]bool
		var counts [8]int
		for i := 0; i < workers; i++ {
			start, end := len(xs.items)*i/workers, len(xs.items)*(i+1)/workers
			wg.Add(1)
			go func(i, start, end int) {
				defer wg.Done()
				if filter {
					counts[i], success[i] = p.chunk(xs.items[start:end], nil, selected[start:end])
				} else {
					counts[i], success[i] = p.chunk(xs.items[start:end], out[start:end], nil)
				}
			}(i, start, end)
		}
		wg.Wait()
		for i := 0; i < workers; i++ {
			ok = ok && success[i]
			count += counts[i]
		}
	} else {
		count, ok = p.chunk(xs.items, out, selected)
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
	m.charge(at, len(xs.items)*p.steps)
	m.typedTransformHits++
	if filter {
		return filterResult(xs.items, selected, count), true
	}
	return &list{items: out}, true
}
