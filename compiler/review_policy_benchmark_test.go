// Copyright 2026 Naren Yellavula
// SPDX-License-Identifier: Apache-2.0

package compiler

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/nutria-lang/nutriac/token"
)

const (
	reviewPolicyFixtureSHA     = "02f1991546fa2376517d6bb82150c280eec2e871f1a59bd10cc6275721140901"
	reviewPolicyCases          = 19
	reviewPolicyTransitions    = 4096
	reviewPolicyRepresentative = 6 // advisory_partial_publish
	reviewPolicyStepSteps      = 102
	reviewPolicyMixedSteps     = 496003
	reviewPolicyColdSteps      = 496011
	reviewPolicyOutput         = "4096\n"
)

// Copy only the exact pinned fixture. Neither evolving example source nor other
// files in a developer's checkout can contaminate the measured package.
func reviewPolicyFixture(tb testing.TB) string {
	tb.Helper()
	raw, err := os.ReadFile(filepath.Join(benchmarkFixtureDir, "review_policy", "main.nutria"))
	if err != nil {
		tb.Fatal(err)
	}
	if got := fmt.Sprintf("%x", sha256.Sum256(raw)); got != reviewPolicyFixtureSHA {
		tb.Fatalf("review policy v1 fixture hash changed: %s", got)
	}
	path := filepath.Join(tb.TempDir(), "main.nutria")
	if err = os.WriteFile(path, raw, 0600); err != nil {
		tb.Fatal(err)
	}
	return path
}
func reviewPolicyPrepare(path string, vm bool, out io.Writer) (*machine, *module, token.Pos) {
	m := &machine{}
	if vm {
		m.enableBytecode(true)
	}
	pkg, at := m.preparePackage(path, out, false)
	return m, pkg, at
}
func reviewPolicyRows(tb testing.TB, m *machine, pkg *module, at token.Pos) *list {
	tb.Helper()
	rows, ok := m.call(pkg.funcs["CostCases"], at, nil).(*list)
	if !ok || rows.length() != reviewPolicyCases {
		tb.Fatal("incorrect pinned cases")
	}
	// Exercise each frozen independent expected outcome before benchmarking.
	for i := 0; i < rows.length(); i++ {
		if m.call(pkg.funcs["CostCheck"], at, []any{rows.item(i)}) != true {
			tb.Fatalf("fixture %d mismatch", i)
		}
	}
	return rows
}
func checkReviewPolicyResult(tb testing.TB, m *machine, at token.Pos, got any, row *tupleValue) {
	tb.Helper()
	r, ok := got.(inputResult)
	if !ok || r.failure != nil {
		tb.Fatalf("expected successful pinned publish transition, got %v", got)
	}
	pair, ok := r.value.(*tupleValue)
	if !ok {
		tb.Fatal("expected pair")
	}
	want := &tupleValue{items: row.items[4:6]}
	eq, invalid := m.equalTuple(at, pair, want, 0)
	if !eq || invalid != "" {
		tb.Fatalf("exact next state/proposed action mismatch: %s", invalid)
	}
}
func reviewPolicySteps(tb testing.TB, got, want int) {
	tb.Helper()
	if got != want {
		tb.Fatalf("billed steps changed: got %d, want %d", got, want)
	}
}

// Instrumentation only, available on VM builds; no runtime API is added.
func reviewPolicyVMStats(m *machine, fn *function) (int, bool) {
	if m.bytecode == nil {
		return 0, false
	}
	v := reflect.ValueOf(m.bytecode).Elem()
	executed := v.FieldByName("executed")
	if !executed.IsValid() {
		return 0, false
	}
	plan := v.FieldByName("plans").MapIndex(reflect.ValueOf(fn))
	return int(executed.Int()), plan.IsValid() && !plan.IsNil()
}
func TestPinnedReviewPolicyWorkload(t *testing.T) {
	path := reviewPolicyFixture(t)
	for _, vm := range []bool{false, true} {
		if vm && !ExperimentalVMAvailable {
			continue
		}
		name := "reference"
		if vm {
			name = "explicitVM"
		}
		t.Run(name, func(t *testing.T) {
			m, pkg, at := reviewPolicyPrepare(path, vm, io.Discard)
			rows := reviewPolicyRows(t, m, pkg, at)
			expected := map[string]int{"": 2372, "terminal": 430, "stale_revision": 216, "incomplete_coverage": 216, "finding_conflict": 216, "stale_evidence": 216, "open_finding": 215, "coverage_regression": 215}
			actual := map[string]int{}
			for i := 0; i < reviewPolicyTransitions; i++ {
				row := rows.item(i % reviewPolicyCases).(*tupleValue)
				code := row.items[3].(string)
				if row.items[2].(bool) != (code == "") {
					t.Fatalf("bad fixture acceptance %d", i)
				}
				actual[code]++
			}
			if !reflect.DeepEqual(expected, actual) {
				t.Fatalf("fixture mix differs: %v", actual)
			}
			row := rows.item(reviewPolicyRepresentative).(*tupleValue)
			m.steps = 0
			got := m.call(pkg.funcs["Step"], at, row.items[:2])
			stepSteps := m.steps
			reviewPolicySteps(t, stepSteps, reviewPolicyStepSteps)
			checkReviewPolicyResult(t, m, at, got, row)
			m.steps = 0
			before, _ := reviewPolicyVMStats(m, pkg.funcs["Step"])
			if got := m.call(pkg.funcs["CostBatch"], at, []any{int64(reviewPolicyTransitions)}); got != int64(reviewPolicyTransitions) {
				t.Fatal(got)
			}
			batchSteps := m.steps
			reviewPolicySteps(t, batchSteps, reviewPolicyMixedSteps)
			after, eligible := reviewPolicyVMStats(m, pkg.funcs["Step"])
			var out bytes.Buffer
			fresh, pkg2, at2 := reviewPolicyPrepare(path, vm, &out)
			fresh.call(fresh.mainEntry(pkg2, at2), at2, nil)
			coldSteps := fresh.steps
			reviewPolicySteps(t, coldSteps, reviewPolicyColdSteps)
			if out.String() != reviewPolicyOutput {
				t.Fatalf("cold output %q", out.String())
			}
			out.Reset()
			if err := RunWithOptions(path, &out, RunOptions{ExperimentalBytecode: vm, AllowRead: []string{}}); err != nil || out.String() != reviewPolicyOutput {
				t.Fatalf("public run %q: %v", out.String(), err)
			}
			if coldSteps >= DefaultRunSteps || batchSteps >= DefaultRunSteps {
				t.Fatal("fixture exceeds ordinary budget")
			}
			t.Logf("checked=%d accepted=%d rejected=%d step=%d batch=%d cold=%d eligible=%t actual vm executions=%d typed range hits=%d typed list hits=%d", reviewPolicyTransitions, actual[""], reviewPolicyTransitions-actual[""], stepSteps, batchSteps, coldSteps, eligible, after-before, m.typedLoopHits, m.typedLoopListHits)
		})
	}
}

func benchReviewPolicyStep(b *testing.B, vm bool) {
	path := reviewPolicyFixture(b)
	m, pkg, at := reviewPolicyPrepare(path, vm, io.Discard)
	rows := reviewPolicyRows(b, m, pkg, at)
	row := rows.item(reviewPolicyRepresentative).(*tupleValue)
	step := pkg.funcs["Step"]
	args := row.items[:2]
	m.steps = 0
	got := m.call(step, at, args)
	reviewPolicySteps(b, m.steps, reviewPolicyStepSteps)
	checkReviewPolicyResult(b, m, at, got, row)
	before, eligible := reviewPolicyVMStats(m, step)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		m.steps, m.written = 0, 0
		got = m.call(step, at, args)
	}
	b.StopTimer()
	reviewPolicySteps(b, m.steps, reviewPolicyStepSteps)
	checkReviewPolicyResult(b, m, at, got, row)
	b.ReportMetric(float64(reviewPolicyStepSteps), "steps/op")
	b.ReportMetric(1, "transitions/op")
	if vm {
		after, _ := reviewPolicyVMStats(m, step)
		b.ReportMetric(float64(after-before)/float64(b.N), "vm_calls/op")
		if eligible {
			b.ReportMetric(1, "step_vm_eligible")
		} else {
			b.ReportMetric(0, "step_vm_eligible")
		}
	}
}
func benchReviewPolicyMixed(b *testing.B, vm bool) {
	path := reviewPolicyFixture(b)
	m, pkg, at := reviewPolicyPrepare(path, vm, io.Discard)
	reviewPolicyRows(b, m, pkg, at)
	work := pkg.funcs["CostBatch"]
	args := []any{int64(reviewPolicyTransitions)}
	m.steps = 0
	got := m.call(work, at, args)
	if got != int64(reviewPolicyTransitions) {
		b.Fatal(got)
	}
	reviewPolicySteps(b, m.steps, reviewPolicyMixedSteps)
	before, _ := reviewPolicyVMStats(m, pkg.funcs["Step"])
	typedBefore := m.typedLoopHits + m.typedLoopListHits
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		m.steps, m.written = 0, 0
		got = m.call(work, at, args)
	}
	b.StopTimer()
	if got != int64(reviewPolicyTransitions) {
		b.Fatal(got)
	}
	reviewPolicySteps(b, m.steps, reviewPolicyMixedSteps)
	b.ReportMetric(float64(m.steps), "steps/op")
	b.ReportMetric(reviewPolicyTransitions, "transitions/op")
	if vm {
		after, _ := reviewPolicyVMStats(m, pkg.funcs["Step"])
		b.ReportMetric(float64(after-before)/float64(b.N), "vm_calls/op")
		b.ReportMetric(float64(m.typedLoopHits+m.typedLoopListHits-typedBefore)/float64(b.N), "typed_hits/op")
	}
}
func benchRunReviewPolicy(b *testing.B, vm bool) {
	path := reviewPolicyFixture(b)
	var out bytes.Buffer
	m, pkg, at := reviewPolicyPrepare(path, vm, &out)
	m.call(m.mainEntry(pkg, at), at, nil)
	reviewPolicySteps(b, m.steps, reviewPolicyColdSteps)
	if out.String() != reviewPolicyOutput {
		b.Fatal(out.String())
	}
	steps := m.steps
	run := func() {
		out.Reset()
		if err := RunWithOptions(path, &out, RunOptions{ExperimentalBytecode: vm, AllowRead: []string{}}); err != nil {
			b.Fatal(err)
		}
	}
	run()
	if out.String() != reviewPolicyOutput {
		b.Fatal(out.String())
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		run()
	}
	b.StopTimer()
	if out.String() != reviewPolicyOutput {
		b.Fatal(out.String())
	}
	b.ReportMetric(float64(steps), "steps/op")
	b.ReportMetric(reviewPolicyTransitions, "transitions/op")
}

// Explicit experimental VM activation stays a separate benchmark, so regular
// and accelerated reference suites remain directly comparable by row name.
func BenchmarkReviewPolicyVM(b *testing.B) {
	if !ExperimentalVMAvailable {
		b.Skip("experimental VM not linked")
	}
	b.Run("EvalReviewPolicyStep", func(b *testing.B) { benchReviewPolicyStep(b, true) })
	b.Run("EvalReviewPolicy4096", func(b *testing.B) { benchReviewPolicyMixed(b, true) })
	b.Run("RunReviewPolicy4096", func(b *testing.B) { benchRunReviewPolicy(b, true) })
}
