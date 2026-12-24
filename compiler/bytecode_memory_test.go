//go:build nutria_experimental_vm && !js && !wasip1

// Copyright 2026 Naren Yellavula
// SPDX-License-Identifier: Apache-2.0

package compiler

import (
	"bytes"
	"testing"
)

func TestBytecodeCacheDoesNotRetainClosureInstances(t *testing.T) {
	const program = `pkg main
fun Twice(x) { return x * 2 }
fun Fallback(x) { return Len([x]) }
fun Main() {
    let total = 0
    for i := 1..1000 {
        let add = fun(x) { return x + i }
        let constant = fun() { return 7 }
        total += add(1) + constant() + Twice(1) + Fallback(i)
    }
    Println(total)
}`
	path := source(t, t.TempDir(), "main.nutria", program)
	var ref bytes.Buffer
	var tree machine
	entry := tree.prepare(path, &ref, true)
	tree.call(entry, entry.decl.Name.At, nil)
	const want = "511500\n"
	if ref.String() != want {
		t.Fatalf("unexpected oracle %q", ref.String())
	}
	for _, fused := range []bool{false, true} {
		var out bytes.Buffer
		var m machine
		m.enableBytecode(fused)
		entry := m.prepare(path, &out, true)
		for iteration := 0; iteration < 2; iteration++ {
			out.Reset()
			m.steps, m.written = 0, 0
			m.call(entry, entry.decl.Name.At, nil)
			if out.String() != want || m.steps != tree.steps {
				t.Fatalf("fused=%t output=%q steps=%d/%d", fused, out.String(), m.steps, tree.steps)
			}
			// Negative caching remains valuable for stable named declarations;
			// closure instances are fresh runtime values and must never be keys.
			if len(m.bytecode.plans) != 3 {
				t.Fatalf("fused=%t retained %d plan entries, want exactly 3 named declarations", fused, len(m.bytecode.plans))
			}
			for fn := range m.bytecode.plans {
				if fn.anonymous {
					t.Fatal("cached a closure instance")
				}
			}
			if m.bytecode.plans[entry.pkg.funcs["Twice"]] == nil {
				t.Fatal("eligible function was not cached")
			}
			if p, known := m.bytecode.plans[entry.pkg.funcs["Fallback"]]; !known || p != nil {
				t.Fatal("stable ineligible declaration was not negatively cached")
			}
		}
	}
}
