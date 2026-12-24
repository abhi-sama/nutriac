//go:build nutria_experimental_vm && !js && !wasip1

// Copyright 2026 Naren Yellavula
// SPDX-License-Identifier: Apache-2.0

package compiler

import "github.com/nutria-lang/nutriac/token"

// Lowering limits functions to 2,048 operations and 128 registers, so
// signed 16-bit operands cover every index and the -1 sentinel.
type bcInstr struct {
	op                           bcOp
	d, a, b, data                int16
	site, first, count, maxDepth uint16
}
type bcStepSite struct{ site, depth uint16 }

func bcJumpTarget(op bcOp) bool {
	return op == bcJump || op == bcTrue || op == bcFalse || op == bcRangeNext
}

// Pack after lowering has finalized jumps. Fuse only contiguous, purely
// metering operations; never cross a branch target or move a check past
// an operation that can have an effect or fail.
func (p *bytecodePlan) pack(lower []bcLowerOp, fuse bool) {
	count := len(lower)
	p.positions = make([]token.Pos, count)
	targets := make([]bool, count+1)
	remap := make([]int16, count+1)
	for i, op := range lower {
		p.positions[i] = op.at
		if bcJumpTarget(op.op) {
			targets[op.data] = true
		}
	}
	p.ops = make([]bcInstr, 0, count)
	for i := 0; i < count; {
		remap[i] = int16(len(p.ops))
		ins := bcInstr{site: uint16(i)}
		j := i
		if lower[j].op == bcMeter {
			ins.first = uint16(len(p.stepSites))
			for {
				depth := uint16(lower[j].data)
				p.stepSites = append(p.stepSites, bcStepSite{uint16(j), depth})
				ins.count++
				if depth > ins.maxDepth {
					ins.maxDepth = depth
				}
				j++
				if !fuse || j == count || targets[j] || lower[j].op != bcMeter {
					break
				}
			}
			if !fuse || j == count || targets[j] {
				ins.op = bcMeter
				p.ops = append(p.ops, ins)
				i = j
				continue
			}
		}
		op := lower[j]
		ins.op, ins.d, ins.a, ins.b, ins.data = op.op, int16(op.d), int16(op.a), int16(op.b), int16(op.data)
		ins.site = uint16(j)
		p.ops = append(p.ops, ins)
		i = j + 1
	}
	remap[count] = int16(len(p.ops))
	for i := range p.ops {
		if bcJumpTarget(p.ops[i].op) {
			p.ops[i].data = remap[p.ops[i].data]
		}
	}
}

func (m *machine) meterBytecode(p *bytecodePlan, ins bcInstr, base int) {
	n := int(ins.count)
	if ins.op == bcMeter && n == 1 {
		site := p.stepSites[ins.first]
		at := p.positions[site.site]
		m.step(at)
		if site.depth != 0 && base+int(site.depth) > maxEvalNesting {
			m.fail(at, "expression evaluation limit exceeded")
		}
		return
	}
	limit := DefaultRunSteps + m.stepBudgetDelta
	if m.embedded == nil && n <= limit-m.steps && base+int(ins.maxDepth) <= maxEvalNesting {
		m.steps += n
		return
	}
	// Replay original step events on a tight budget or near the depth
	// ceiling. For each event, the budget check precedes the depth check.
	for _, check := range p.stepSites[int(ins.first) : int(ins.first)+n] {
		at := p.positions[check.site]
		m.step(at)
		if check.depth != 0 && base+int(check.depth) > maxEvalNesting {
			m.fail(at, "expression evaluation limit exceeded")
		}
	}
}
