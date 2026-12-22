//go:build nutria_experimental_typed_loop && !nutria_experimental_parallel && cgo && (darwin || linux)

package compiler

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/nutria-lang/nutriac/internal/loopnative"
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

// Native tests are separate: when Clang is unavailable, only these tests
// skip. A Go-only build still runs the full differential suite.
func TestTypedLoopLLVMParity(t *testing.T) {
	testTypedLoopParity(t, compileNative)
}

func TestTypedLoopLLVMArithmeticFailures(t *testing.T) {
	testTypedLoopArithmeticFailures(t, compileNative)
}

func TestTypedLoopLLVMRangeEdges(t *testing.T) {
	testTypedLoopRangeEdges(t, compileNative)
}

func TestTypedLoopLLVMRetryAfterUnsupportedInput(t *testing.T) {
	testTypedLoopRetryAfterUnsupportedInput(t, compileNative)
}

func BenchmarkTypedLoopLLVM(b *testing.B) {
	benchmarkTypedLoop(b, []string{"LLVM"}, compileNative)
}
