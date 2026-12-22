//go:build nutria_experimental_typed_loop && !nutria_experimental_parallel && cgo && (darwin || linux)

package compiler

import (
	"context"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/nutria-lang/nutriac/internal/loopnative"
	"github.com/nutria-lang/nutriac/token"
)

// Lower the same validated typed IR to C as a portable LLVM frontend.
// The intermediate .ll file is retained in each test's temporary directory.
// LLVM's optimizer can turn constant register indices into native SSA values.
func loopC(p *loopPlan) string {
	var b strings.Builder
	line := func(f string, a ...any) { fmt.Fprintf(&b, f+"\n", a...) }
	line("#include <stdint.h>")
	line("#include <string.h>")
	line("#include <math.h>")
	line("static double as_float(uint64_t x){double y; memcpy(&y,&x,8); return y;}")
	line("static uint64_t as_bits(double x){uint64_t y; memcpy(&y,&x,8); return y;}")
	line("int64_t run_loop(uint64_t *slots, int64_t start, int64_t end, int inclusive, int64_t budget){")
	line("uint64_t v[%d]={0};", p.registers)
	line("int64_t left=budget;")
	for _, s := range p.slots {
		line("v[%d]=slots[%d];", s.id, s.id)
	}
	line("for(int64_t i=start; i<end || (inclusive && i==end); ++i){")
	line("v[%d]=(uint64_t)i;", p.index)
	for pc, x := range p.code {
		line("L%d: ;", pc)
		switch x.op {
		case loopTick:
			line("if(left<=0)return -1; --left;")
		case loopConst:
			line("v[%d]=UINT64_C(%d);", x.dst, x.bits)
		case loopCopy:
			line("v[%d]=v[%d];", x.dst, x.a)
		case loopBranch:
			line("if(!v[%d])goto L%d;", x.a, x.dst)
		case loopJump:
			line("goto L%d;", x.dst)
		default:
			operators := map[loopOp]string{loopAdd: "+", loopSub: "-", loopMul: "*", loopDiv: "/", loopMod: "%", loopEq: "==", loopNe: "!=", loopLt: "<", loopLe: "<=", loopGt: ">", loopGe: ">="}
			op := operators[x.op]
			a, c := fmt.Sprintf("v[%d]", x.a), fmt.Sprintf("v[%d]", x.b)
			if x.kind == loopFloat {
				a, c = "as_float("+a+")", "as_float("+c+")"
				if x.op == loopDiv {
					line("if(%s==0.0)return -1;", c)
				}
				if x.op >= loopEq {
					line("v[%d]=%s%s%s;", x.dst, a, op, c)
				} else {
					line("double r%d=%s%s%s; if(!isfinite(r%d))return -1; v[%d]=as_bits(r%d);", pc, a, op, c, pc, x.dst, pc)
				}
			} else {
				a, c = "(int64_t)"+a, "(int64_t)"+c
				switch x.op {
				case loopAdd, loopSub, loopMul:
					name := map[loopOp]string{loopAdd: "add", loopSub: "sub", loopMul: "mul"}[x.op]
					line("int64_t r%d; if(__builtin_%s_overflow(%s,%s,&r%d))return -1; v[%d]=(uint64_t)r%d;", pc, name, a, c, pc, x.dst, pc)
				case loopDiv, loopMod:
					line("if(%s==0)return -1;", c)
					if x.op == loopDiv {
						line("if(%s==INT64_MIN && %s==-1)return -1;", a, c)
						line("v[%d]=(uint64_t)(%s/%s);", x.dst, a, c)
					} else {
						line("v[%d]=(%s==INT64_MIN && %s==-1)?0:(uint64_t)(%s%%%s);", x.dst, a, c, a, c)
					}
				default:
					line("v[%d]=%s%s%s;", x.dst, a, op, c)
				}
			}
		}
	}
	line("L%d: ; if(i==end)break;", len(p.code))
	line("}")
	for _, s := range p.slots {
		if s.written {
			line("slots[%d]=v[%d];", s.id, s.id)
		}
	}
	line("return budget-left; }")
	return b.String()
}

func compileNative(tb testing.TB, p *loopPlan) (loopNative, time.Duration, int64) {
	tb.Helper()
	clang := os.Getenv("NUTRIA_LLVM_CLANG")
	if clang == "" {
		var err error
		clang, err = exec.LookPath("clang")
		if err != nil {
			tb.Skip("LLVM clang unavailable")
		}
	}
	dir := tb.TempDir()
	c, ll, lib := filepath.Join(dir, "loop.c"), filepath.Join(dir, "loop.ll"), filepath.Join(dir, "loop.so")
	if err := os.WriteFile(c, []byte(loopC(p)), 0600); err != nil {
		tb.Fatal(err)
	}
	start := time.Now()
	for _, args := range [][]string{
		{"-O3", "-fno-fast-math", "-ffp-contract=off", "-S", "-emit-llvm", c, "-o", ll},
		{"-O3", "-fPIC", map[bool]string{true: "-dynamiclib", false: "-shared"}[runtime.GOOS == "darwin"], ll, "-o", lib},
	} {
		if output, err := exec.Command(clang, args...).CombinedOutput(); err != nil {
			tb.Fatalf("clang: %v\n%s", err, output)
		}
	}
	l, err := loopnative.Open(lib)
	if err != nil {
		tb.Fatal(err)
	}
	elapsed := time.Since(start)
	tb.Cleanup(l.Close)
	info, err := os.Stat(lib)
	if err != nil {
		tb.Fatal(err)
	}
	return func(regs *[loopMaxRegisters]uint64, start, end int64, inclusive bool, budget int64) (int64, bool) {
		return l.Run(regs[:], start, end, inclusive, budget)
	}, elapsed, info.Size()
}

func typedLoopRunner(tb testing.TB, program string) (*machine, func(...any) any) {
	tb.Helper()
	root := tb.TempDir()
	path := filepath.Join(root, "main.nutria")
	if err := os.WriteFile(path, []byte(program), 0600); err != nil {
		tb.Fatal(err)
	}
	m := &machine{root: root, extension: ".nutria", out: io.Discard, loaded: map[string]*module{}, loading: map[string]bool{}}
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

var loopWorkloads = []struct {
	name, source string
	args         []any
}{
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

func TestTypedLoopParity(t *testing.T) {
	for _, w := range loopWorkloads {
		t.Run(w.name, func(t *testing.T) {
			m, run := typedLoopRunner(t, w.source)
			want, fail := loopCapture(run, w.args...)
			if fail != nil {
				t.Fatal(fail)
			}
			wantSteps := m.steps
			m.typedLoopMode = true
			got, fail := loopCapture(run, w.args...)
			if fail != nil || !loopSame(got, want) || wantSteps != m.steps || m.typedLoopHits != 1 {
				t.Fatalf("Go IR: %v %v steps=%d want %v/%d hits=%d", got, fail, m.steps, want, wantSteps, m.typedLoopHits)
			}
			var compileTime time.Duration
			var size int64
			cache := map[*loopPlan]loopNative{}
			m.typedLoopNative = func(p *loopPlan) loopNative {
				if cache[p] == nil {
					cache[p], compileTime, size = compileNative(t, p)
				}
				return cache[p]
			}
			got, fail = loopCapture(run, w.args...)
			if fail != nil || !loopSame(got, want) || wantSteps != m.steps || m.typedLoopHits != 2 {
				t.Fatalf("LLVM: %v %v steps=%d want %v/%d hits=%d", got, fail, m.steps, want, wantSteps, m.typedLoopHits)
			}
			t.Logf("value=%v steps=%d compile+load=%s native library=%d bytes", got, m.steps, compileTime, size)
			// Exhaustively test every budget boundary in a short run, including
			// exact diagnostic locations and steps billed before failure.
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
				for _, native := range []bool{false, true} {
					m.typedLoopMode = true
					prev := m.typedLoopNative
					if !native {
						m.typedLoopNative = nil
					}
					v2, e2 := loopCapture(run, args...)
					m.typedLoopNative = prev
					if !loopSame(v1, v2) || !reflect.DeepEqual(e1, e2) || m.steps != n1 {
						t.Fatalf("limit %d native=%v: %v/%v/%d != %v/%v/%d", limit, native, v1, e1, n1, v2, e2, m.steps)
					}
				}
			}
			m.stepBudgetDelta = 0
			// Cached entry guards reject changed dynamic input type; the original
			// evaluator supplies the same output or error.
			args[1] = "not numeric"
			m.typedLoopMode = false
			v1, e1 := loopCapture(run, args...)
			n1 := m.steps
			m.typedLoopMode = true
			v2, e2 := loopCapture(run, args...)
			if !loopSame(v1, v2) || !reflect.DeepEqual(e1, e2) || m.steps != n1 {
				t.Fatal("dynamic guard changed behavior")
			}
		})
	}
}

func TestTypedLoopArithmeticFailures(t *testing.T) {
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
			for _, native := range []bool{false, true} {
				if native {
					m.typedLoopNative = func(p *loopPlan) loopNative { f, _, _ := compileNative(t, p); return f }
				}
				_, e2 := loopCapture(run, c.seed)
				if !reflect.DeepEqual(e1, e2) || m.steps != n1 {
					t.Fatalf("native=%v changed error or step count: %v vs %v", native, e1, e2)
				}
			}
		})
	}
}

func BenchmarkTypedLoop(b *testing.B) {
	for _, w := range loopWorkloads {
		for _, mode := range []string{"Interpreter", "GoIR", "LLVM"} {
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
							cached[p], compilation, bytes = compileNative(b, p)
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

func TestTypedLoopRangeEdges(t *testing.T) {
	m, run := typedLoopRunner(t, "pkg main\nfun Work(start, end) { let n = 0; for i := start..end { n += 1 }; ret n }\n")
	cache := map[*loopPlan]loopNative{}
	for _, args := range [][]any{{int64(math.MaxInt64 - 1), int64(math.MaxInt64)}, {int64(math.MinInt64), int64(math.MinInt64 + 1)}, {int64(1), int64(1)}, {int64(3), int64(1)}} {
		m.typedLoopMode = false
		want := run(args...)
		steps := m.steps
		for _, native := range []bool{false, true} {
			m.typedLoopMode = true
			m.typedLoopNative = nil
			if native {
				m.typedLoopNative = func(p *loopPlan) loopNative {
					if cache[p] == nil {
						cache[p], _, _ = compileNative(t, p)
					}
					return cache[p]
				}
			}
			if got := run(args...); !loopSame(got, want) || m.steps != steps {
				t.Fatalf("range %v native=%v: %v != %v", args, native, got, want)
			}
		}
	}
}
