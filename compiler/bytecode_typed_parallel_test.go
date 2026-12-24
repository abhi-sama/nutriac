//go:build nutria_experimental_vm && nutria_experimental_typed_loop && nutria_experimental_parallel && !js && !wasip1

// Copyright 2026 Naren Yellavula
// SPDX-License-Identifier: Apache-2.0

package compiler

import (
	"reflect"
	"testing"
)

func TestHybridParallelExecutorIsolation(t *testing.T) {
	// The exact same pure loop uses typed IR in a normal call, but neither
	// typed range execution nor VM execution in guarded worker replay.
	m, pkg, at := parallelMachine(t, parallelFixture)
	m.enableBytecode(true)
	want := m.call(pkg.funcs["Uneven"], at, []any{int64(80)})
	if m.typedLoopHits != 1 || m.bytecode.executed != 1 {
		t.Fatalf("ordinary call missed hybrid path: typed=%d vm=%d", m.typedLoopHits, m.bytecode.executed)
	}
	items := []any{int64(80), int64(90), int64(100)}
	// First force guarded serial replay, then actual workers. Both must
	// agree with the normal evaluator without charging speculative steps.
	for _, workers := range []int{-1, 2} {
		ref, refPkg, refAt := parallelMachine(t, parallelFixture)
		ref.parallelWorkers = -1
		ref.typedTransformDisabled = true
		expected, err := attemptTransform(ref, refAt, []any{&list{items: items}, refPkg.funcs["Uneven"]}, false, true)
		if err != nil || !reflect.DeepEqual(expected.items[0], want) {
			t.Fatal(err)
		}
		m.steps, m.parallelWorkers = 0, workers
		m.typedTransformDisabled = true
		got, err := attemptTransform(m, at, []any{&list{items: items}, pkg.funcs["Uneven"]}, false, true)
		if err != nil || !reflect.DeepEqual(expected, got) || ref.steps != m.steps ||
			m.typedLoopHits != 1 || m.bytecode.executed != 1 || m.parallelWorkerActive() {
			t.Fatalf("workers=%d got=%v err=%v steps=%d/%d typed=%d vm=%d", workers, got, err, m.steps, ref.steps, m.typedLoopHits, m.bytecode.executed)
		}
	}
	// Existing typed Map and ParallelMap still take their own path.
	m.typedTransformDisabled = false
	m.parallelWorkers = -1
	items = []any{int64(1), int64(2), int64(3), int64(4), int64(5), int64(6), int64(7), int64(8)}
	for _, parallel := range []bool{false, true} {
		got, err := attemptTransform(m, at, []any{&list{items: items}, pkg.funcs["Square"]}, false, parallel)
		if err != nil || got.items[7] != int64(64) || m.bytecode.executed != 1 || m.typedLoopHits != 1 {
			t.Fatalf("parallel=%v got=%v err=%v", parallel, got, err)
		}
	}
	if m.typedTransformHits != 2 {
		t.Fatalf("collection hits=%d", m.typedTransformHits)
	}
}
