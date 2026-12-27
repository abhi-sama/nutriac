package compiler

import (
	"bytes"
	"context"
	"io"
	"reflect"
	"testing"
)

func TestSingleReturnClosureScope(t *testing.T) {
	entry := source(t, t.TempDir(), "main.nutria", `pkg main
fun Main() {}
fun Probe(n) {
    let direct = fun(x: Int) { return x + n }
    let local = fun(y: Int) { let z = y + n; return z }
    return direct(3) + local(4)
}
`)
	m := &machine{}
	pkg, at := m.preparePackage(entry, io.Discard, false)
	parent := frame{fn: pkg.funcs["Probe"]}
	parent.bindArgs([]any{int64(10)})
	var fast, slow *function
	for expr := range m.closures {
		if len(expr.Lambda.Body) == 1 {
			fast = m.closeFunction(&parent, expr)
		} else {
			slow = m.closeFunction(&parent, expr)
		}
	}
	if fast == nil || slow == nil || !fast.noLocals || slow.noLocals {
		t.Fatal("closure scope eligibility must be local to the closure and only cover a single return")
	}
	old := *fast
	old.noLocals = false
	args := []any{int64(3)}
	call := func(fn *function, args []any) (result any, err error) {
		defer m.captureDiagnostic(&err)
		result = m.call(fn, at, args)
		return
	}
	for _, input := range [][]any{args, {"bad"}, nil} {
		for budget := 0; budget <= 12; budget++ {
			m.steps = 0
			m.stepBudgetDelta = budget - DefaultRunSteps
			want, wantErr := call(&old, input)
			wantSteps := m.steps
			m.steps = 0
			got, gotErr := call(fast, input)
			if !reflect.DeepEqual(got, want) || !reflect.DeepEqual(gotErr, wantErr) || m.steps != wantSteps || m.calls != 0 || m.nesting != 0 {
				t.Fatalf("budget %d input %v got %v/%v/%d want %v/%v/%d", budget, input, got, gotErr, m.steps, want, wantErr, wantSteps)
			}
		}
	}
	m.steps = 0
	m.stepBudgetDelta = 0
	if v := m.call(pkg.funcs["Probe"], at, []any{int64(10)}); v != int64(27) {
		t.Fatal(v)
	}
	// The test measures the existing reference scope path against the new
	// no-locals path, not Go's absolute allocation count on a particular OS.
	measure := func(fn *function) float64 {
		return testing.AllocsPerRun(100, func() { m.steps = 0; _ = m.call(fn, at, args) })
	}
	before, after := measure(&old), measure(fast)
	if before-after < 1 {
		t.Fatalf("expected removal of an empty lexical scope allocation: before %v, after %v", before, after)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	for _, fn := range []*function{&old, fast} {
		m.steps = 0
		m.embedded = &embeddedRun{ctx: ctx, done: ctx.Done()}
		var failure any
		func() { defer func() { failure = recover() }(); m.call(fn, at, args) }()
		if e, ok := failure.(embeddedCancellation); !ok || e.err != context.Canceled || m.steps != 0 || m.calls != 0 || m.nesting != 0 {
			t.Fatalf("cancellation %v", failure)
		}
	}
}

func TestSingleReturnClosureNestedCapture(t *testing.T) {
	entry := source(t, t.TempDir(), "main.nutria", `pkg main
fun Apply(f, v) { return f(v) }
fun Main() {
    let n = 10
    let outer = fun(x) { return Apply(fun(y) { return x + y + n }, 5) }
    n = 99
    Println(outer(2))
}
`)
	if result := Check(entry, nil); len(result.Diagnostics) != 0 {
		t.Fatal(result.Diagnostics)
	}
	var out bytes.Buffer
	if err := Run(entry, &out); err != nil || out.String() != "17\n" {
		t.Fatalf("output=%q, error=%v", out.String(), err)
	}
}
