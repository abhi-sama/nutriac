//go:build nutria_experimental_typed_loop

package compiler

import "github.com/nutria-lang/nutriac/ast"

// Limit cached positive type shapes per site. Every type mismatch can retry;
// the Go-only executor replaces old plans in bounded round-robin order.
const loopSiteVariants = 4

// Chosen from five pinned cold/warm workload sweeps: at 32 iterations
// the empty-loop margin was only 9%; at 64 every cold path won by at least
// 1.8x on the M1. Revisit with representative application workloads.
const typedLoopMinIterations = 64

type loopSite struct {
	eligible bool
	plans    [loopSiteVariants]*loopPlan
	next     int
}

func rangeHasMinimumIterations(start, end int64, inclusive bool, minimum uint64) bool {
	if minimum == 0 {
		return true
	}
	if end < start {
		return false
	}
	// Unsigned subtraction after signed ordering is exact even across
	// MinInt64..MaxInt64. Do not add 1 to a potentially maximal distance.
	distance := uint64(end) - uint64(start)
	if inclusive {
		return distance >= minimum-1
	}
	return distance >= minimum
}

func (m *machine) typedLoopSite(s ast.Stmt) *loopSite {
	if m.typedLoopPlans == nil {
		m.typedLoopPlans = make(map[*ast.Expr]*loopSite)
	}
	if site := m.typedLoopPlans[s.Value]; site != nil {
		return site
	}
	m.typedLoopStructuralChecks++
	site := &loopSite{eligible: structurallyEligibleLoop(s)}
	m.typedLoopPlans[s.Value] = site
	return site
}

func (m *machine) selectTypedLoopPlan(f *frame, s ast.Stmt, site *loopSite, iteratorKind loopType, regs *[loopMaxRegisters]uint64) *loopPlan {
	free := -1
	for i, p := range site.plans {
		if p == nil {
			free = i
			break
		}
		if p.iteratorKind == iteratorKind && p.loadRegisters(f, regs) {
			return p
		}
	}
	// The test-only native loader owns compiled library lifetimes; do not
	// evict its variants. Go execution has no such retained native state.
	if free < 0 && m.typedLoopNative != nil {
		return nil
	}
	m.typedLoopLowerings++
	p := lowerTypedLoop(f, s, iteratorKind)
	if p == nil || !p.loadRegisters(f, regs) {
		// Dynamic failures are deliberately not memoized, even when all
		// currently cached successful shapes fail their entry guards.
		return nil
	}
	if free >= 0 {
		site.plans[free] = p
	} else {
		site.plans[site.next] = p
		site.next = (site.next + 1) % len(site.plans)
	}
	return p
}
