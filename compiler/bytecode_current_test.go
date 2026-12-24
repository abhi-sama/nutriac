//go:build nutria_experimental_vm && !js && !wasip1

// Copyright 2026 Naren Yellavula
// SPDX-License-Identifier: Apache-2.0

package compiler

import (
	"bytes"
	"reflect"
	"testing"
)

// The source spelling changed after the VM branch forked. Ensure both
// spellings retain their own diagnostic spans in both VM encodings.
func TestBytecodeCurrentReturnSpelling(t *testing.T) {
	for _, keyword := range []string{"ret", "return"} {
		for _, body := range []string{keyword + " value", keyword} {
			path := source(t, t.TempDir(), "main.nutria", "pkg main\nfun Work(value) Int { "+body+" }\nfun Main() { Println(Work(\"wrong\")) }\n")
			var baseline bytes.Buffer
			want := RunWithOptions(path, &baseline, RunOptions{IncludeSource: true})
			if want == nil {
				t.Fatal("expected a return diagnostic")
			}
			for _, fused := range []bool{false, true} {
				var output bytes.Buffer
				var got error
				if fused {
					got = RunWithOptions(path, &output, RunOptions{IncludeSource: true, ExperimentalBytecode: true})
				} else {
					// Unfused execution is no longer selected by the CLI;
					// retain a direct internal correctness oracle.
					var m machine
					m.enableBytecode(false)
					func() {
						defer m.captureDiagnostic(&got)
						entry := m.prepare(path, &output, true)
						m.call(entry, entry.decl.Name.At, nil)
					}()
				}
				if !reflect.DeepEqual(want, got) || baseline.String() != output.String() {
					t.Fatalf("%s fused=%t: tree=%q %v; VM=%q %v", keyword, fused, baseline.String(), want, output.String(), got)
				}
			}
		}
	}
}
