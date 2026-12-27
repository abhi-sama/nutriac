package compiler

import (
	"math"

	"github.com/nutria-lang/nutriac/ast"
)

type dictSumPlan struct {
	accumulator string
	key         string
	steps       int64
	reversed    bool
}

// A bounded syntactic proof for exactly one dictionary-key reduction.
// No arbitrary field expressions, calls, branches, mutations, indexing
// other containers, or additional assignment. Unlike general IR lowering,
// matching this fixed shape is constant work and needs no cache.
func matchDictListSum(s ast.Stmt) (dictSumPlan, bool) {
	if len(s.Names) != 1 || s.Names[0].Text == "_" || len(s.Body) != 1 {
		return dictSumPlan{}, false
	}
	stmt := s.Body[0]
	if stmt.Kind != "assign" || len(stmt.Names) != 1 {
		return dictSumPlan{}, false
	}
	name, iterator := stmt.Names[0].Text, s.Names[0].Text
	if name == "_" || name == iterator || stmt.Value == nil {
		return dictSumPlan{}, false
	}
	plan := dictSumPlan{accumulator: name}
	expr := stmt.Value
	switch stmt.Op {
	case "+":
		// Loop tick, assignment, compound operation, index, receiver, key.
		plan.steps = 6
	case "":
		// Loop tick, assignment, binary, accumulator, index, receiver, key.
		plan.steps = 7
		if expr.Kind != "binary" || expr.Text != "+" || len(expr.Args) != 2 {
			return dictSumPlan{}, false
		}
		a, b := expr.Args[0], expr.Args[1]
		if a.Kind == "identifier" && a.Text == name {
			expr = b
		} else if b.Kind == "identifier" && b.Text == name {
			expr = a
			plan.reversed = true
		} else {
			return dictSumPlan{}, false
		}
	default:
		return dictSumPlan{}, false
	}
	if expr.Kind != "index" || len(expr.Args) != 2 || expr.Args[0].Kind != "identifier" || expr.Args[0].Text != iterator || expr.Args[1].Kind != "string" {
		return dictSumPlan{}, false
	}
	key, ok := expr.Args[1].StringValue.(string)
	if !ok {
		return dictSumPlan{}, false
	}
	plan.key = key
	return plan, true
}

// The caller has already applied the ordinary list threshold, cancellation,
// nesting, and parallel-accounting guards. No user code runs within this
// loop and the dictionary is not changed. Guard every lookup and arithmetic
// operation; on failure, publish no locals or steps and replay normally.
func (m *machine) tryTypedDictListSum(f *frame, s ast.Stmt, xs *list) bool {
	plan, ok := matchDictListSum(s)
	if !ok {
		return false
	}
	seed, ok := loopLocal(f, plan.accumulator)
	if !ok {
		return false
	}
	kind, bits := loopScalar(seed)
	if kind != loopInt && kind != loopFloat {
		return false
	}
	budget := int64(DefaultRunSteps + m.stepBudgetDelta - m.steps)
	if budget < 0 || int64(xs.length()) > budget/plan.steps {
		return false
	}
	xs.iterating++
	defer func() { xs.iterating-- }()
	// Box the immutable string key once, not for each dictionary lookup.
	key := any(plan.key)
	switch kind {
	case loopInt:
		total := int64(bits)
		for i := 0; i < xs.length(); i++ {
			item := xs.item(i)
			d, ok := item.(*ordered)
			if !ok || d == nil || d.set {
				return false
			}
			amount, ok := d.items[key].(int64)
			if !ok {
				return false
			}
			total, ok = addInt(total, amount)
			if !ok {
				return false
			}
		}
		if !f.assign(plan.accumulator, total) {
			return false
		}
	case loopFloat:
		total := math.Float64frombits(bits)
		for i := 0; i < xs.length(); i++ {
			item := xs.item(i)
			d, ok := item.(*ordered)
			if !ok || d == nil || d.set {
				return false
			}
			amount, ok := d.items[key].(float64)
			if !ok {
				return false
			}
			if plan.reversed {
				total = amount + total
			} else {
				total += amount
			}
			if math.IsInf(total, 0) || math.IsNaN(total) {
				return false
			}
		}
		if !f.assign(plan.accumulator, total) {
			return false
		}
	}
	m.steps += int(int64(xs.length()) * plan.steps)
	m.typedLoopHits++
	m.typedLoopListHits++
	return true
}
