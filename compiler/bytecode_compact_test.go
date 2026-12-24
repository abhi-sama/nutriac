//go:build nutria_experimental_vm && !js && !wasip1

// Copyright 2026 Naren Yellavula
// SPDX-License-Identifier: Apache-2.0

package compiler

import (
	"bytes"
	"reflect"
	"testing"
	"unsafe"

	"github.com/nutria-lang/nutriac/token"
)

func TestBytecodePackSizesAndJumpTargets(t *testing.T) {
	layout := unsafe.Sizeof(bcInstr{})
	wide := unsafe.Sizeof(bcLowerOp{})
	if layout >= wide {
		t.Fatalf("compact instruction=%d wide=%d", layout, wide)
	}
	path := source(t, t.TempDir(), "main.nutria", vmBudgetProgram)
	var m machine
	var out bytes.Buffer
	entry := m.prepare(path, &out, true)
	compact := lowerBytecodeMode(entry, false)
	fused := lowerBytecodeMode(entry, true)
	if compact == nil || fused == nil || len(fused.ops) >= len(compact.ops) {
		t.Fatal("metering was not fused")
	}
	t.Logf("instruction: %d to %d bytes (source locations separate); entry: %d to %d instructions", wide, layout, len(compact.ops), len(fused.ops))
	if fn := entry.pkg.funcs["Double"]; fn != nil {
		a, b := lowerBytecodeMode(fn, false), lowerBytecodeMode(fn, true)
		t.Logf("Double: %d to %d instructions", len(a.ops), len(b.ops))
	}
	run := func(plan *bytecodePlan, budget int) (string, error) {
		out.Reset()
		m.steps, m.written, m.nesting, m.calls = 0, 0, 0, 0
		m.stepBudgetDelta = budget - DefaultRunSteps
		m.bytecode = newBytecodeState()
		if plan != nil {
			m.bytecode.plans[entry] = plan
		}
		if plan == compact {
			m.bytecode.compactOnly = true
		}
		if plan == nil {
			m.bytecode = nil
		}
		var err error
		func() { defer m.captureDiagnostic(&err); m.call(entry, entry.decl.Name.At, nil) }()
		return out.String(), err
	}
	for budget := 1; budget <= 200; budget++ {
		before, diag := run(nil, budget)
		for _, plan := range []*bytecodePlan{compact, fused} {
			after, next := run(plan, budget)
			if before != after || !reflect.DeepEqual(diag, next) {
				t.Fatalf("budget %d: tree=%q %v, VM=%q %v", budget, before, diag, after, next)
			}
		}
	}
}

func TestFusedMeterChecksBudgetBeforeDepth(t *testing.T) {
	pos := []token.Pos{{File: "example.nutria", Line: 1, Column: 1}, {File: "example.nutria", Line: 2, Column: 1}}
	p := bytecodePlan{positions: pos, stepSites: []bcStepSite{{0, 1}, {1, 2}}}
	ins := bcInstr{count: 2, maxDepth: 2}
	for _, c := range []struct {
		budget, base, steps int
		want                string
	}{
		{1, maxEvalNesting - 1, 1, "execution step limit exceeded (configured limit: 1)"},
		{2, maxEvalNesting - 1, 2, "expression evaluation limit exceeded"},
		{2, maxEvalNesting - 2, 2, ""},
	} {
		m := machine{stepBudgetDelta: c.budget - DefaultRunSteps}
		var err error
		func() { defer m.captureDiagnostic(&err); m.meterBytecode(&p, ins, c.base) }()
		if m.steps != c.steps {
			t.Fatalf("step count %d want %d", m.steps, c.steps)
		}
		if c.want == "" {
			if err != nil {
				t.Fatal(err)
			}
		} else if d, ok := err.(*token.Diagnostic); !ok || d.At != pos[1] || d.Message != c.want {
			t.Fatalf("got %v; want %q at %v", err, c.want, pos[1])
		}
	}
}

func TestBytecodeRuntimeOptionsSelectDifferentCachedPlans(t *testing.T) {
	path := source(t, t.TempDir(), "main.nutria", vmBudgetProgram)
	var m machine
	entry := m.prepare(path, &bytes.Buffer{}, true)
	target := entry.pkg.funcs["Double"]
	m.enableBytecode(false)
	compact := m.bytecodePlan(target)
	if compact == nil || compact != m.bytecode.plans[target] || len(compact.ops) != 7 {
		t.Fatalf("compact mode didn't cache the unfused Double plan")
	}
	m.enableBytecode(true)
	fused := m.bytecodePlan(target)
	if fused == nil || fused != m.bytecode.plans[target] || len(fused.ops) != 3 {
		t.Fatalf("fused mode didn't cache the fused Double plan")
	}
}
