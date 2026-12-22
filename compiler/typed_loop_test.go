//go:build nutria_experimental_typed_loop && !nutria_experimental_parallel

package compiler

import (
	"context"
	"io"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/nutria-lang/nutriac/token"
)

func typedLoopRunner(tb testing.TB, program string) (*machine, func(...any) any) {
	tb.Helper()
	root := tb.TempDir()
	path := filepath.Join(root, "main.nutria")
	if err := os.WriteFile(path, []byte(program), 0600); err != nil {
		tb.Fatal(err)
	}
	m := &machine{root: root, extension: ".nutria", out: io.Discard, loaded: map[string]*module{}, loading: map[string]bool{}}
	m.typedLoopBypassThreshold = true
	at := token.Pos{File: path, Line: 1, Column: 1}
	fn := m.load(root, at).funcs["Work"]
	if fn == nil {
		tb.Fatal("missing Work")
	}
	return m, func(args ...any) any {
		m.steps, m.written = 0, 0
		return m.call(fn, at, args)
	}
}

type loopWorkload struct {
	name, source string
	args         []any
}

var loopWorkloads = []loopWorkload{
	{"IntegerSum", `pkg main
fun Work(n, seed) {
    let total = seed
    for i := 1..n {
        total += i * i
    }
    ret total
}`, []any{int64(20000), int64(0)}},
	{"BranchArithmetic", `pkg main
fun Work(n, seed) {
    let total = seed
    for i := 1..n {
        if i % 3 == 0 {
            total += i * 2
        } else {
            total -= i
        }
    }
    ret total
}`, []any{int64(20000), int64(0)}},
	{"FloatRecurrence", `pkg main
fun Work(n, seed) {
    let x = seed
    for i := 1..n {
        x = x * 0.9999 + 0.005
    }
    ret x
}`, []any{int64(20000), float64(0.5)}},
}

func loopCapture(run func(...any) any, args ...any) (value any, failure any) {
	defer func() { failure = recover() }()
	value = run(args...)
	return
}

func loopSame(a, b any) bool {
	if x, ok := a.(float64); ok {
		y, ok := b.(float64)
		return ok && math.Float64bits(x) == math.Float64bits(y)
	}
	return reflect.DeepEqual(a, b)
}

type loopTestCompiler func(testing.TB, *loopPlan) (loopNative, time.Duration, int64)

// Select one executor per test invocation. The baseline interpreter is
// always available, irrespective of the presence of cgo or Clang.
func useLoopTestBackend(tb testing.TB, m *machine, compile loopTestCompiler) {
	if compile == nil {
		return
	}
	cache := map[*loopPlan]loopNative{}
	m.typedLoopNative = func(p *loopPlan) loopNative {
		if cache[p] == nil {
			cache[p], _, _ = compile(tb, p)
		}
		return cache[p]
	}
}

func TestTypedLoopParity(t *testing.T) { testTypedLoopParity(t, nil) }

func testTypedLoopParity(t *testing.T, compile loopTestCompiler) {
	for _, w := range loopWorkloads {
		t.Run(w.name, func(t *testing.T) {
			m, run := typedLoopRunner(t, w.source)
			want, fail := loopCapture(run, w.args...)
			if fail != nil {
				t.Fatal(fail)
			}
			wantSteps := m.steps
			m.typedLoopMode = true
			useLoopTestBackend(t, m, compile)
			got, fail := loopCapture(run, w.args...)
			if fail != nil || !loopSame(got, want) || wantSteps != m.steps || m.typedLoopHits != 1 {
				t.Fatalf("value=%v failure=%v steps=%d want %v/%d hits=%d", got, fail, m.steps, want, wantSteps, m.typedLoopHits)
			}
			// Exhaustively test every budget boundary on a short run.
			args := append([]any(nil), w.args...)
			args[0] = int64(5)
			m.typedLoopMode = false
			run(args...)
			steps := m.steps
			for limit := 0; limit <= steps+1; limit++ {
				m.stepBudgetDelta = limit - DefaultRunSteps
				m.typedLoopMode = false
				v1, e1 := loopCapture(run, args...)
				n1 := m.steps
				m.typedLoopMode = true
				v2, e2 := loopCapture(run, args...)
				if !loopSame(v1, v2) || !reflect.DeepEqual(e1, e2) || m.steps != n1 {
					t.Fatalf("limit %d: %v/%v/%d != %v/%v/%d", limit, v1, e1, n1, v2, e2, m.steps)
				}
			}
			m.stepBudgetDelta = 0
			// A successful monomorphic plan guards later incompatible input.
			args[1] = "not numeric"
			m.typedLoopMode = false
			v1, e1 := loopCapture(run, args...)
			n1 := m.steps
			m.typedLoopMode = true
			hits := m.typedLoopHits
			v2, e2 := loopCapture(run, args...)
			if !loopSame(v1, v2) || !reflect.DeepEqual(e1, e2) || m.steps != n1 || m.typedLoopHits != hits {
				t.Fatal("dynamic guard changed behavior")
			}
		})
	}
}

func TestTypedLoopArithmeticFailures(t *testing.T) { testTypedLoopArithmeticFailures(t, nil) }

func testTypedLoopArithmeticFailures(t *testing.T, compile loopTestCompiler) {
	for _, c := range []struct {
		body string
		seed any
	}{
		{"total += 1", int64(math.MaxInt64)},
		{"total -= 1", int64(math.MinInt64)},
		{"total *= 2", int64(math.MaxInt64)},
		{"total /= 0", int64(6)},
		{"total /= -1", int64(math.MinInt64)}, // unary literal is unsupported; ordinary fallback is required
		{"total *= 2.0", math.MaxFloat64},
		{"total /= 0.0", float64(1)},
	} {
		t.Run(c.body, func(t *testing.T) {
			m, run := typedLoopRunner(t, "pkg main\nfun Work(seed) { let total = seed; for i := 1..3 { "+c.body+" }; ret total }\n")
			_, e1 := loopCapture(run, c.seed)
			n1 := m.steps
			if e1 == nil {
				t.Fatal("expected baseline failure")
			}
			m.typedLoopMode = true
			useLoopTestBackend(t, m, compile)
			_, e2 := loopCapture(run, c.seed)
			if !reflect.DeepEqual(e1, e2) || m.steps != n1 {
				t.Fatalf("changed error or step count: %v vs %v", e1, e2)
			}
		})
	}
}

func BenchmarkTypedLoop(b *testing.B) {
	benchmarkTypedLoop(b, []string{"Interpreter", "GoIR"}, nil)
}

func benchmarkTypedLoop(b *testing.B, modes []string, compile loopTestCompiler) {
	for _, w := range loopWorkloads {
		for _, mode := range modes {
			b.Run(w.name+"/"+mode, func(b *testing.B) {
				m, run := typedLoopRunner(b, w.source)
				want := run(w.args...)
				steps := m.steps
				m.typedLoopMode = mode != "Interpreter"
				var compilation time.Duration
				var bytes int64
				cached := map[*loopPlan]loopNative{}
				if mode == "LLVM" {
					m.typedLoopNative = func(p *loopPlan) loopNative {
						if cached[p] == nil {
							cached[p], compilation, bytes = compile(b, p)
						}
						return cached[p]
					}
				}
				start := time.Now()
				got := run(w.args...)
				cold := time.Since(start)
				if !loopSame(got, want) || m.steps != steps || m.typedLoopMode && m.typedLoopHits != 1 {
					b.Fatalf("parity failed: %v %v %d %d hits=%d", got, want, m.steps, steps, m.typedLoopHits)
				}
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					got = run(w.args...)
				}
				b.StopTimer()
				if !loopSame(got, want) || m.steps != steps {
					b.Fatal("benchmark parity failed")
				}
				b.ReportMetric(float64(steps), "steps/op")
				b.ReportMetric(float64(cold.Nanoseconds()), "cold-ns")
				if mode == "LLVM" {
					b.ReportMetric(float64(compilation.Nanoseconds()), "compile-ns")
					b.ReportMetric(float64(bytes), "native-B")
				}
			})
		}
	}
}

// A cancellable embedded run must never enter the speculative path, even if
// not yet cancelled. The original evaluator owns its cancellation checkpoints.
func TestTypedLoopCancelledAndUnsupported(t *testing.T) {
	m, run := typedLoopRunner(t, loopWorkloads[0].source)
	m.typedLoopMode = true
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	m.embedded = &embeddedRun{ctx: ctx, done: ctx.Done()}
	run(loopWorkloads[0].args...)
	if m.typedLoopHits != 0 {
		t.Fatal("entered compiled loop with cancellable context")
	}
	cancel()
	_, e := loopCapture(run, loopWorkloads[0].args...)
	if _, ok := e.(embeddedCancellation); !ok {
		t.Fatalf("expected embedded cancellation, got %v", e)
	}
	for _, body := range []string{"let y = i; total += y", "if i == 2 { break }; total += i", "i = 7; total += i"} {
		t.Run(body, func(t *testing.T) {
			m, run := typedLoopRunner(t, "pkg main\nfun Work() { let total = 0; for i := 1..3 { "+body+" }; ret total }\n")
			v1, e1 := loopCapture(run)
			n1 := m.steps
			m.typedLoopMode = true
			v2, e2 := loopCapture(run)
			if m.typedLoopHits != 0 || !loopSame(v1, v2) || !reflect.DeepEqual(e1, e2) || m.steps != n1 {
				t.Fatalf("unsupported loop was not faithfully interpreted")
			}
		})
	}
}

func TestTypedLoopRangeEdges(t *testing.T) { testTypedLoopRangeEdges(t, nil) }

func testTypedLoopRangeEdges(t *testing.T, compile loopTestCompiler) {
	m, run := typedLoopRunner(t, "pkg main\nfun Work(start, end) { let n = 0; for i := start..end { n += 1 }; ret n }\n")
	useLoopTestBackend(t, m, compile)
	for _, args := range [][]any{{int64(math.MaxInt64 - 1), int64(math.MaxInt64)}, {int64(math.MinInt64), int64(math.MinInt64 + 1)}, {int64(1), int64(1)}, {int64(3), int64(1)}} {
		m.typedLoopMode = false
		want := run(args...)
		steps := m.steps
		m.typedLoopMode = true
		if got := run(args...); !loopSame(got, want) || m.steps != steps {
			t.Fatalf("range %v: %v != %v", args, got, want)
		}
	}
}

func TestTypedLoopRetryAfterUnsupportedInput(t *testing.T) {
	testTypedLoopRetryAfterUnsupportedInput(t, nil)
}

// Incompatible non-scalar and scalar type-shape invocations must not poison
// the same AST loop for later valid values within one machine.
func testTypedLoopRetryAfterUnsupportedInput(t *testing.T, compile loopTestCompiler) {
	for _, seed := range []any{"not numeric", float64(1)} {
		m, run := typedLoopRunner(t, loopWorkloads[0].source)
		useLoopTestBackend(t, m, compile)
		m.typedLoopMode = true
		_, fail := loopCapture(run, int64(3), seed)
		if fail == nil || m.typedLoopHits != 0 {
			t.Fatalf("expected initial fallback: %v, hits=%d", fail, m.typedLoopHits)
		}
		m.typedLoopMode = false
		want := run(int64(3), int64(0))
		steps := m.steps
		m.typedLoopMode = true
		if got := run(int64(3), int64(0)); !loopSame(got, want) || m.steps != steps || m.typedLoopHits != 1 {
			t.Fatalf("valid later invocation did not specialize: got=%v steps=%d hits=%d", got, m.steps, m.typedLoopHits)
		}
	}
}

// A loop with only register-local operations has no reason to allocate a
// warmed register file. Keep this isolated from the outer function-call
// machinery so the test does not pin unrelated boxing/allocation behavior.
func TestTypedLoopGoRegisterFrameDoesNotAllocate(t *testing.T) {
	program, err := Parse("loop.nutria", "pkg main\nfun Work() { for i := 1..3 { if i == 1 {} } }\n")
	if err != nil {
		t.Fatal(err)
	}
	stmt := program.Functions[0].Body[0]
	m := &machine{}
	m.typedLoopBypassThreshold = true
	m.typedLoopMode = true
	f := &frame{fn: &function{}}
	r := interval{start: 1, end: 3, step: 1}
	run := func() {
		m.steps = 0
		if !m.tryTypedLoop(f, stmt, r) {
			t.Fatal("expected specialization")
		}
	}
	run()
	if allocs := testing.AllocsPerRun(100, run); allocs != 0 {
		t.Fatalf("warmed register-only Go loop allocated %g times", allocs)
	}
}
