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

// No-local matching should no longer allocate a scope stack per invocation.
func TestCompactMatchBindingFreeScalarAllocation(t *testing.T) {
	path := source(t, t.TempDir(), "main.nutria", `pkg main
fun Pick(n) { match n { case 7 -> return n; else -> return 0 } }
fun PickResult(r) { match r { ok(_) -> return 7; err(_, _) -> return 0 } }
fun Main() {}
`)
	var m machine
	entry := m.prepare(path, io.Discard, true)
	for _, tc := range []struct {
		name string
		arg  any
	}{
		{"Pick", int64(7)},
		{"PickResult", inputResult{value: int64(7)}},
	} {
		fn := entry.pkg.funcs[tc.name]
		args := []any{tc.arg}
		if !fn.noLocals || fn.compactLocals {
			t.Fatalf("%s should elide its scopes", tc.name)
		}
		allocs := testing.AllocsPerRun(1000, func() {
			m.steps = 0
			if got := m.call(fn, fn.decl.Name.At, args); got != int64(7) {
				panic("scope elision changed the value")
			}
		})
		if allocs != 0 {
			t.Fatalf("%s allocated %.2f times; expected no scope stack", tc.name, allocs)
		}
	}
}

func TestCompactMatchBindingAwareScalarAllocation(t *testing.T) {
	path := source(t, t.TempDir(), "main.nutria", `pkg main
fun TypeGuard(n) { match n { case Int(value) if value < 0 -> return 0; case Int(value) -> return value; else -> return 0 } }
fun ResultValue(r) { match r { ok(value) -> return value; err(code, message) -> return message } }
fun Main() {}
`)
	var m machine
	entry := m.prepare(path, io.Discard, true)
	for _, tc := range []struct {
		name string
		arg  any
	}{{"TypeGuard", int64(7)}, {"ResultValue", inputResult{value: int64(7)}}} {
		fn := entry.pkg.funcs[tc.name]
		args := []any{tc.arg}
		if !fn.compactLocals || fn.noLocals {
			t.Fatalf("%s should reuse compact locals", tc.name)
		}
		allocs := testing.AllocsPerRun(1000, func() {
			m.steps = 0
			if got := m.call(fn, fn.decl.Name.At, args); got != int64(7) {
				panic("match binding changed the value")
			}
		})
		if allocs != 0 {
			t.Fatalf("%s allocated %.2f times; expected no scope maps", tc.name, allocs)
		}
	}
}
