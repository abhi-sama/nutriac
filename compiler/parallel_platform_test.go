//go:build !nutria_experimental_typed_loop || nutria_experimental_parallel

package compiler

import (
	"bytes"
	"context"
	"errors"
	"math"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

func TestParallelPlatformPolicy(t *testing.T) {
	previous := runtime.GOMAXPROCS(4)
	defer runtime.GOMAXPROCS(previous)
	m := &machine{}
	wasm := runtime.GOOS == "js" || runtime.GOOS == "wasip1"
	for _, tc := range []struct {
		items, steps int
		filter       bool
		want         int
	}{
		{0, 0, false, 0}, {32, 0, false, 0}, {127, 0, false, 0},
		{128, 0, false, 2}, {256, 0, false, 4}, {8192, 0, false, 4},
		{512, 5, false, 0}, {2048, 5, false, 2}, {8192, 5, false, 4},
		{2048, 5, true, 0}, {8192, 5, true, 4}, {32768, 5, true, 4},
		{8192, 19, true, 4},
	} {
		want := tc.want
		if wasm {
			want = 0
		}
		if got := m.parallelWorkerCount(tc.items, tc.steps, tc.filter); got != want {
			t.Fatalf("%+v: worker count %d want %d", tc, got, want)
		}
	}
	runtime.GOMAXPROCS(1)
	if got := m.parallelWorkerCount(65536, 100, false); got != 0 {
		t.Fatalf("one scheduler slot: %d", got)
	}
	runtime.GOMAXPROCS(2)
	wantTwo := 2
	if wasm {
		wantTwo = 0
	}
	if got := m.parallelWorkerCount(65536, 5, true); got != wantTwo {
		t.Fatalf("two scheduler slots: %d want %d", got, wantTwo)
	}
	m.parallelWorkers = -1
	if got := m.parallelWorkerCount(65536, 100, false); got != 0 {
		t.Fatalf("forced serial: %d", got)
	}
	m.parallelWorkers = 4
	want := 4
	if wasm {
		want = 0
	}
	if got := m.parallelWorkerCount(8, 5, false); got != want {
		t.Fatalf("private force: %d want %d", got, want)
	}
	m.parallelWorker = true
	if got := m.parallelWorkerCount(65536, 100, false); got != 0 {
		t.Fatalf("nested workers: %d", got)
	}
}

func TestParallelPlatformSemantics(t *testing.T) {
	m, pkg, at := parallelMachine(t, typedTransformFixture+"\nfun Positive(x: Int) Bool { return x > 0 }\n")
	wasm := runtime.GOOS == "js" || runtime.GOOS == "wasip1"
	large := make([]any, 32768)
	for i := range large {
		large[i] = int64(i - 16384)
	}
	fail := append([]any(nil), large...)
	fail[3000], fail[23000] = int64(math.MaxInt64), int64(math.MaxInt64)
	for _, tc := range []struct {
		name   string
		items  []any
		filter bool
	}{
		{"Square", large, false}, {"Positive", large, true}, {"Polynomial", large, false},
		{"Square", fail, false}, {"FloatSquare", []any{math.Copysign(0, -1), 0.0, 1.5}, false},
		{"Native", []any{int64(1), int64(2), int64(3)}, false},
		{"Local", []any{int64(1), int64(2), int64(3)}, false},
		{"Nested", []any{int64(1), int64(2), int64(3)}, false},
		{"PredicateFail", []any{int64(3), int64(1), int64(2)}, true},
		{"Square", nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			xs := &list{boxed: tc.items}
			args := []any{xs, pkg.funcs[tc.name]}
			// Compare a full run and two budget boundaries on each target.
			m.steps, m.typedTransformDisabled, m.stepBudgetDelta = 0, true, 0
			_, _ = attemptTransform(m, at, args, tc.filter, false)
			observed := m.steps
			for _, limit := range []int{DefaultRunSteps, max(1, observed-1), max(1, observed)} {
				m.steps, m.typedTransformDisabled, m.stepBudgetDelta = 0, true, limit-DefaultRunSteps
				want, werr := attemptTransform(m, at, args, tc.filter, false)
				steps := m.steps
				for _, typed := range []bool{false, true} {
					for _, workers := range []int{0, 4} {
						m.steps, m.typedTransformDisabled, m.parallelWorkers, m.parallelRuns = 0, !typed, workers, 0
						got, err := attemptTransform(m, at, args, tc.filter, true)
						if !sameListResult(want, got) || !reflect.DeepEqual(werr, err) || steps != m.steps || xs.mapping != 0 || m.parallelWorker {
							t.Fatalf("typed=%v workers=%d limit=%d steps=%d/%d err=%v/%v", typed, workers, limit, m.steps, steps, err, werr)
						}
						if wasm && m.parallelRuns != 0 {
							t.Fatal("WASM started a worker")
						}
						if got != nil {
							for i, v := range got.boxedView() {
								if f, ok := v.(float64); ok && math.Float64bits(f) != math.Float64bits(want.item(i).(float64)) {
									t.Fatal("float bits changed")
								}
							}
						}
					}
				}
			}
		})
	}
}

func TestParallelPlatformGuardAndCancellation(t *testing.T) {
	m, pkg, at := parallelMachine(t, typedTransformFixture)
	var out bytes.Buffer
	m.out = &out
	// A deliberately corrupted static proof must not permit console output,
	// even when the small-work policy runs on the original machine.
	m.parallelProofs().pure[pkg.funcs["Noisy"].decl.Name.At] = true
	m.parallelWorkers = 0
	_, err := attemptTransform(m, at, []any{&list{boxed: []any{int64(1)}}, pkg.funcs["Noisy"]}, false, true)
	if err == nil || !strings.Contains(err.Error(), "worker isolation") || out.Len() != 0 || m.parallelWorker {
		t.Fatalf("fallback guard: %v, output %q", err, out.String())
	}

	// Embedding remains denied for parallel APIs, not silently enabled by
	// the serial fallback. Its cancellable sequential evaluator remains intact.
	const program = `pkg main
import collections/list
fun Work(x: Int) Int { Println(x); return x }
fun Main() { let _ = list.Map([1, 2, 3], Work) }
`
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	w := &cancelOnWrite{cancel: cancel}
	if err := RunEmbedded(ctx, EmbeddedOptions{Source: program, Stdout: w}); !errors.Is(err, context.Canceled) || w.String() != "1\n" {
		t.Fatalf("embedded cancellation: %v output=%q", err, w.String())
	}
	denied := strings.ReplaceAll(strings.ReplaceAll(program, "Println(x); ", ""), "list.Map(", "list.ParallelMap(")
	if err := RunEmbedded(context.Background(), EmbeddedOptions{Source: denied, Stdout: &out}); err == nil || !strings.Contains(err.Error(), "only in script runs") || out.Len() != 0 {
		t.Fatalf("embedding restriction: %v output=%q", err, out.String())
	}
}

type cancelOnWrite struct {
	bytes.Buffer
	cancel context.CancelFunc
}

func (w *cancelOnWrite) Write(p []byte) (int, error) {
	n, err := w.Buffer.Write(p)
	if bytes.Contains(p, []byte("\n")) {
		w.cancel()
	}
	return n, err
}
func (w *cancelOnWrite) WriteString(s string) (int, error) {
	n, err := w.Buffer.WriteString(s)
	if strings.Contains(s, "\n") {
		w.cancel()
	}
	return n, err
}
