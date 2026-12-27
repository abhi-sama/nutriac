package compiler

import (
	"math"

	"github.com/nutria-lang/nutriac/ast"
)

// This slice is deliberately read-only and uses a single element binding.
// The outer guard has excluded cancellation and parallel accounting. The
// original iterator interval and all existing native code remain unchanged.
func (m *machine) tryTypedNumericList(f *frame, s ast.Stmt, xs *list) bool {
	if xs == nil || xs.length() == 0 || m.typedLoopNative != nil || m.typedLoopUnfused {
		return false
	}
	if !m.typedLoopBypassThreshold && xs.length() < typedLoopMinIterations {
		return false
	}
	if first, ok := xs.item(int(0)).(*ordered); ok && first != nil && !first.set {
		if m.tryTypedDictListSum(f, s, xs) {
			return true
		}
		m.typedLoopFallbacks++
		return false
	}
	kind, _ := loopScalar(xs.item(int(0)))
	if kind != loopInt && kind != loopFloat {
		// Non-numeric lists may become numeric on a later invocation.
		// Do not examine the body or cache this dynamic rejection.
		m.typedLoopFallbacks++
		return false
	}
	site := m.typedLoopSite(s)
	if !site.eligible {
		m.typedLoopFallbacks++
		return false
	}
	var registers [loopMaxRegisters]uint64
	p := m.selectTypedLoopPlan(f, s, site, kind, &registers)
	if p == nil {
		m.typedLoopFallbacks++
		return false
	}
	budget := int64(DefaultRunSteps + m.stepBudgetDelta - m.steps)
	// The exact sum validates each value during its single checked pass.
	// Keep the preflight for general IR loops, where speculative arithmetic
	// before a late type mismatch may be much more expensive.
	sum, isSum := p.fast.listSum(uint8(p.index), kind)
	if budget < int64(xs.length()) || !isSum && (!numericStorageEnabled || xs.rawNumbers() == nil) && !numericListHomogeneous(xs.boxedView(), kind) {
		m.typedLoopFallbacks++
		return false
	}
	// Match the ordinary list iterator's ownership boundary. The specialized
	// body cannot invoke callbacks, resize, replace an item or mutate aliases.
	xs.iterating++
	defer func() { xs.iterating-- }()
	var used int64
	var ok bool
	if numericStorageEnabled && xs.rawNumbers() != nil {
		raw := xs.rawNumbers()
		if isSum {
			used, ok = executeRawListSum(&registers, sum, raw.bits, budget)
		} else {
			used, ok = p.fast.executeRawList(&registers, p.index, raw.bits, kind, budget)
		}
	} else if isSum {
		used, ok = executeListSum(&registers, sum, xs.boxedView(), budget)
	} else {
		used, ok = p.fast.executeList(&registers, p.index, xs.boxedView(), kind, budget)
	}
	if !m.finishTypedLoop(f, p, &registers, budget, used, ok) {
		return false
	}
	m.typedLoopListHits++
	return true
}

// Keep the guard valid for each invocation because Nutria Lists are mutable
// through aliases. No retained element storage or homogeneity cache.
func numericListHomogeneous(items []any, kind loopType) bool {
	switch kind {
	case loopInt:
		for _, item := range items {
			if _, ok := item.(int64); !ok {
				return false
			}
		}
	case loopFloat:
		for _, item := range items {
			v, ok := item.(float64)
			if !ok || math.IsNaN(v) || math.IsInf(v, 0) {
				return false
			}
		}
	default:
		return false
	}
	return true
}
