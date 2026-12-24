//go:build nutria_experimental_vm && !js && !wasip1

// Copyright 2026 Naren Yellavula
// SPDX-License-Identifier: Apache-2.0

package compiler

import (
	"sort"

	"github.com/nutria-lang/nutriac/ast"
)

// Retain only the binding-to-register mapping and source statement, never
// the lowerer's scratch map or runtime values. The mapping is taken before
// the iterator binding is introduced, preserving lexical shadowing.
type bcTypedRange struct {
	stmt     ast.Stmt
	bindings []bcTypedBinding
}
type bcTypedBinding struct {
	name string
	reg  int
}

func (c *bcLowerer) typedRange(s ast.Stmt) *bcTypedRange {
	// The existing typed range executor supports a single named iterator.
	if len(s.Names) != 1 || s.Names[0].Text == "_" {
		return nil
	}
	bindings := make([]bcTypedBinding, 0, len(c.bindings))
	for name, reg := range c.bindings {
		bindings = append(bindings, bcTypedBinding{name, reg})
	}
	sort.Slice(bindings, func(i, j int) bool { return bindings[i].reg < bindings[j].reg })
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

	// Bridge scalar locals once at the loop boundary, not per iteration.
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
		value, _ := loopLocal(&f, binding.name)
		regs[binding.reg] = packBC(value)
	}
	return true
}
