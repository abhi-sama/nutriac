//go:build !js && !wasip1

// Copyright 2026 Naren Yellavula
// SPDX-License-Identifier: Apache-2.0

package compiler

import (
	"io"
	"testing"
)

// A tagged build must not penalize ordinary calls when the experimental
// executors are disabled. Prebox the argument, load once, and avoid any
// user allocation or arithmetic boxing so this catches a frame escape.
func TestOrdinaryCallFrameAllocation(t *testing.T) {
	path := source(t, t.TempDir(), "main.nutria", `pkg main
fun Identity(n) { return n }
fun Main() {}
`)
	var m machine
	entry := m.prepare(path, io.Discard, true)
	fn := entry.pkg.funcs["Identity"]
	args := []any{int64(7)}
	if got := m.call(fn, fn.decl.Name.At, args); got != args[0] || m.steps != 2 {
		t.Fatalf("got %v steps=%d", got, m.steps)
	}
	allocs := testing.AllocsPerRun(1000, func() {
		m.steps = 0
		if got := m.call(fn, fn.decl.Name.At, args); got != args[0] || m.steps != 2 {
			panic("ordinary call parity changed")
		}
	})
	if allocs != 0 {
		t.Fatalf("ordinary scalar identity call allocated %.2f times; expected no heap frame", allocs)
	}
}
