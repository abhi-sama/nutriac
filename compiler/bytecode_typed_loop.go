//go:build nutria_experimental_vm && !js && !wasip1

// Copyright 2026 Naren Yellavula
// SPDX-License-Identifier: Apache-2.0

package compiler

import "github.com/nutria-lang/nutriac/ast"

// Retain only the binding-to-register mapping and source statement, never
// the lowerer's scratch map or runtime values. The mapping is taken before
// the iterator binding is introduced, preserving lexical shadowing.
type bcTypedRange struct {
	stmt     ast.Stmt
	bindings []bcTypedBinding
}
type bcTypedBinding struct {
	name    string
	reg     int
	written bool
}

func (c *bcLowerer) typedRange(s ast.Stmt) *bcTypedRange {
	// Reuse the typed lowerer's structural walk rather than implementing
	// a second AST liveness analysis. Only input/output slots referenced
	// by the loop body cross the boundary; bound expressions have already
	// been evaluated by the VM.
	slots, ok := typedLoopShapeSlots(s)
	if !ok {
		return nil
	}
	bindings := make([]bcTypedBinding, 0, len(slots))
	for _, slot := range slots {
		reg, ok := c.bindings[slot.name]
		if !ok {
			return nil // Not a lexically visible VM register.
		}
		bindings = append(bindings, bcTypedBinding{name: slot.name, reg: reg, written: slot.written})
	}
	return &bcTypedRange{stmt: s, bindings: bindings}
}

func (m *machine) tryBytecodeTypedRange(fn *function, site *bcTypedRange, regs []bcValue, first, last int64) bool {
	// Respect the same eligibility and minimum-work policy as the tree
	// evaluator. In particular, tiny ranges never construct typed plans.
	if !m.typedLoopMode || m.parallelWorkerActive() ||
		m.embedded != nil && m.embedded.done != nil || m.nesting > maxEvalNesting-32 ||
		!m.typedLoopBypassThreshold && !rangeHasMinimumIterations(first, last, true, typedLoopMinIterations) {
		return false
	}
	if !m.typedLoopSite(site.stmt).eligible {
		return false
	}

	// Bridge only scalar locals referenced by the loop once, not per iteration.
	// Existing typed entry guards, plan cache, arithmetic and step checks
	// remain the sole authority. The compact frame handles common cases
	// without a scope map; larger frames use the ordinary local lookup.
	var local compactFrame
	f := frame{fn: fn}
	if len(site.bindings) <= compactWidth {
		f.compact = &local
		for _, binding := range site.bindings {
			f.declare(binding.name, regs[binding.reg].value())
		}
	} else {
		scope := make(map[string]any, len(site.bindings))
		f.scopes = []map[string]any{scope}
		for _, binding := range site.bindings {
			scope[binding.name] = regs[binding.reg].value()
		}
	}
	if !m.tryTypedLoop(&f, site.stmt, interval{start: first, end: last, step: 1}) {
		return false
	}
	// A successful speculative run has published its scalar updates in
	// the private frame. Commit them to the VM exactly once. Other VM
	// registers and bindings are unaffected.
	for _, binding := range site.bindings {
		if !binding.written {
			continue
		}
		value, _ := loopLocal(&f, binding.name)
		regs[binding.reg] = packBC(value)
	}
	return true
}
