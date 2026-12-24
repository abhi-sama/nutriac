//go:build nutria_experimental_vm && (!nutria_experimental_typed_loop || nutria_experimental_parallel) && !js && !wasip1

// Copyright 2026 Naren Yellavula
// SPDX-License-Identifier: Apache-2.0

package compiler

import (
	"bytes"
	"strings"
	"testing"
)

// Guarded serial replay uses the original machine, unlike parallel workers.
// A forged proof must not permit VM execution to bypass native-call guards.
func TestBytecodeParallelReplayIsolation(t *testing.T) {
	for _, fused := range []bool{false, true} {
		m, pkg, at := parallelMachine(t, parallelFixture)
		var output bytes.Buffer
		m.out = &output
		m.enableBytecode(fused)
		m.parallelWorkers = -1
		m.typedTransformDisabled = true
		for _, name := range []string{"Noisy", "NoisyDeep"} {
			fn := pkg.funcs[name]
			m.parallelProofs().pure[fn.decl.Name.At] = true
			xs := &list{items: []any{int64(2)}}
			got, err := attemptTransform(m, at, []any{xs, fn}, false, true)
			if got != nil || err == nil || !strings.Contains(err.Error(), "worker isolation") || output.Len() != 0 || m.bytecode.executed != 0 || xs.mapping != 0 || m.parallelWorker {
				t.Fatalf("fused=%t %s: err=%v output=%q VM calls=%d", fused, name, err, &output, m.bytecode.executed)
			}
		}
	}
}
