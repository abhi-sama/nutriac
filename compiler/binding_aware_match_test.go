package compiler

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/nutria-lang/nutriac/token"
)

// Shared benchmark/test program: named typed and Result arms, guards and
// loop flow deliberately exercise map scopes on the stage-one engine.
const bindingAwareMatchProgram = `pkg main
import core/result
fun Reject(xs, counts) Bool {
    xs[0] += 1
    counts["guards"] += 1
    return false
}
fun Work() Int {
    let total = 0
    let xs = [10]
    let counts = {"guards": 0}
    match xs {
        case List(value) if Reject(value, counts) -> total += 1000
        case List(value) if value[0] == 11 {
            let old = value[0]
            match result.Success(value) {
                ok(payload) { payload[0] += 2; payload = [100]; total += old }
                err(code, message) -> total += 1000
            }
        }
        else -> total += 1000
    }
    match (1, 2) {
        case Tuple(pair) if false -> total += 1000
        case Tuple(pair) { let (left, right) = pair; total += left + right }
        else -> total += 1000
    }
    for i := 0..4 {
        match i {
            case Int(n) if n == 0 -> continue
            case Int(n) if n == 4 -> break
            case Int(n) {
                match result.Failure("oops", "bad") {
                    ok(_) -> total += 1000
                    err(code, message) { code = "changed"; total += n + Len(code) + Len(message) }
                }
            }
            else -> total += 1000
        }
    }
    match result.Failure("oops", "message") {
        ok(_) -> total += 1000
        err(_, message) -> total += Len(message)
    }
    return total + xs[0] + counts["guards"]
}
fun PeakEight(n) Int {
    let total = 0
    match n {
        case Int(value) {
            match result.Success(value) {
                ok(v) {
                    let a = 1; let b = 2; let c = 3; let d = 4; let e = 5
                    total += a+b+c+d+e+v
                }
                err(_, _) {}
            }
        }
        else {}
    }
    match result.Failure("oops", "bad") {
        ok(_) {}
        err(code, message) {
            let a = 1; let b = 2; let c = 3; let d = 4; let e = 5
            total += a+b+c+d+e+Len(code)+Len(message)
        }
    }
    return total
}
fun PeakNine(n) Int {
    let total = 0
    match n {
        case Int(value) {
            match result.Failure("oops", "bad") {
                ok(_) {}
                err(code, message) {
                    let a = 1; let b = 2; let c = 3; let d = 4; let e = 5
                    total += value+a+b+c+d+e+Len(code)+Len(message)
                }
            }
        }
        else {}
    }
    return total
}
fun IgnoredSlot(n) Int {
    let total = 0
    match n {
        case Int(value) {
            match result.Failure("oops", "bad") {
                ok(_) {}
                err(_, message) {
                    let a = 1; let b = 2; let c = 3; let d = 4; let e = 5
                    total += value+a+b+c+d+e+Len(message)
                }
            }
        }
        else {}
    }
    return total
}
fun BadGuard(n) Int {
    match n { case Int(value) if value -> return 0; else -> return 1 }
}
fun BadBody(xs) Int {
    match result.Success(xs) { ok(value) -> return value[2]; err(_, _) -> return 0 }
}
fun Unknown(value) { return "bad" }
fun BadContract(n) Int {
    match n { case Int(value) -> return Unknown(value); else -> return n }
}
fun TailWork(n, total) Int {
    match n {
        case Int(value) if value > 0 -> return TailWork(value - 1, total + value)
        else -> return total
    }
}
fun Main() { Println(Work(), PeakEight(4), PeakNine(4), IgnoredSlot(4), TailWork(10, 0)) }
`

func TestCompactMatchBindingAwareEligibility(t *testing.T) {
	entry := source(t, t.TempDir(), "main.nutria", bindingAwareMatchProgram)
	if d := Check(entry, nil).Diagnostics; len(d) != 0 {
		t.Fatal(d)
	}
	var m machine
	pkg, _ := m.preparePackage(entry, io.Discard, false)
	for _, name := range []string{"Work", "PeakEight", "IgnoredSlot", "BadGuard", "BadBody", "BadContract", "TailWork"} {
		if fn := pkg.funcs[name]; !fn.compactLocals || fn.noLocals {
			t.Fatalf("%s should use compact storage", name)
		}
	}
	if fn := pkg.funcs["PeakNine"]; fn.compactLocals || fn.noLocals {
		t.Fatal("nine simultaneously live names must use maps")
	}
	var out bytes.Buffer
	for _, vm := range []bool{false, true} {
		if vm && !ExperimentalVMAvailable {
			continue
		}
		out.Reset()
		if err := RunWithOptions(entry, &out, RunOptions{ExperimentalBytecode: vm}); err != nil || out.String() != "71 41 26 22 55\n" {
			t.Fatalf("vm=%v: %q, %v", vm, out.String(), err)
		}
	}
}

func TestCompactMatchBindingAwareParity(t *testing.T) {
	entry := source(t, t.TempDir(), "main.nutria", bindingAwareMatchProgram)
	for _, tc := range []struct {
		name string
		args func() []any
		want any
		code string
	}{
		{"Work", func() []any { return nil }, int64(71), ""},
		{"PeakEight", func() []any { return []any{int64(4)} }, int64(41), ""},
		{"PeakNine", func() []any { return []any{int64(4)} }, int64(26), ""},
		{"IgnoredSlot", func() []any { return []any{int64(4)} }, int64(22), ""},
		{"BadGuard", func() []any { return []any{int64(1)} }, nil, token.InvalidValueType},
		{"BadBody", func() []any { return []any{&list{boxed: []any{int64(1)}}} }, nil, token.IndexBounds},
		{"BadContract", func() []any { return []any{int64(1)} }, nil, token.ReturnContractMismatch},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var m machine
			pkg, at := m.preparePackage(entry, io.Discard, false)
			run := func(budget int) (value any, err *token.Diagnostic, steps int) {
				m.steps, m.stepBudgetDelta = 0, budget-DefaultRunSteps
				var got error
				func() {
					defer m.captureDiagnostic(&got)
					value = m.call(pkg.funcs[tc.name], at, tc.args())
				}()
				if got != nil && !errors.As(got, &err) {
					t.Fatal(got)
				}
				if m.calls != 0 || m.nesting != 0 {
					t.Fatal("leaked depth after exit")
				}
				count := 0
				for local := m.compactFree; local != nil; local = local.next {
					count++
					if count > 2 || local.used != 0 || local.bindings != ([compactWidth]localBinding{}) {
						t.Fatal("leaked live arm bindings or scratch frame")
					}
				}
				return value, err, m.steps
			}
			// Retain diagnostics, values and charged steps at each possible
			// step-budget interruption. Re-run using exactly the same input
			// with all eligibility flags disabled, including guard callees.
			value, d, steps := run(DefaultRunSteps)
			if !reflect.DeepEqual(value, tc.want) || (d == nil) != (tc.code == "") || d != nil && d.Code != tc.code {
				t.Fatalf("got %v, %v", value, d)
			}
			type witness struct {
				val   any
				diag  *token.Diagnostic
				steps int
			}
			var compact []witness
			for budget := 1; budget <= steps+1; budget++ {
				v, d, n := run(budget)
				compact = append(compact, witness{v, d, n})
			}
			for _, fn := range pkg.funcs {
				fn.compactLocals, fn.noLocals = false, false
			}
			for i, want := range compact {
				v, d, n := run(i + 1)
				if !reflect.DeepEqual(want, witness{v, d, n}) {
					t.Fatalf("budget %d: compact %+v, map %+v", i+1, want, witness{v, d, n})
				}
			}
		})
	}
}

// Warm one reusable frame, then require that exact frame to be returned
// after each diagnostic. Inspecting only the surviving free-list entries
// would not detect an implementation that silently drops the borrowed frame.
func TestCompactMatchBindingAwareDiagnosticReturnsFrame(t *testing.T) {
	entry := source(t, t.TempDir(), "main.nutria", bindingAwareMatchProgram)
	for _, tc := range []struct {
		name string
		args []any
		code string
	}{
		{"BadGuard", []any{int64(1)}, token.InvalidValueType},
		{"BadBody", []any{&list{boxed: []any{int64(1)}}}, token.IndexBounds},
		{"BadContract", []any{int64(1)}, token.ReturnContractMismatch},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var m machine
			pkg, at := m.preparePackage(entry, io.Discard, false)
			if !pkg.funcs[tc.name].compactLocals {
				t.Fatal("expected compact diagnostic path")
			}
			if got := m.call(pkg.funcs["PeakEight"], at, []any{int64(4)}); got != int64(41) {
				t.Fatalf("warmup got %v", got)
			}
			warm := m.compactFree
			if warm == nil || warm.next != nil || warm.used != 0 || warm.bindings != ([compactWidth]localBinding{}) {
				t.Fatal("warmup should leave exactly one empty reusable frame")
			}
			var err error
			func() {
				defer m.captureDiagnostic(&err)
				m.call(pkg.funcs[tc.name], at, tc.args)
			}()
			var d *token.Diagnostic
			if !errors.As(err, &d) || d.Code != tc.code {
				t.Fatalf("expected %s, got %v", tc.code, err)
			}
			if m.compactFree != warm || warm.next != nil {
				t.Fatal("diagnostic did not return the previously warmed frame")
			}
			if warm.used != 0 || warm.bindings != ([compactWidth]localBinding{}) {
				t.Fatal("diagnostic left live bindings in the returned frame")
			}
		})
	}
}

func TestCompactMatchBindingAwareTailReentry(t *testing.T) {
	entry := source(t, t.TempDir(), "main.nutria", bindingAwareMatchProgram)
	var m machine
	pkg, at := m.preparePackage(entry, io.Discard, false)
	fn := pkg.funcs["TailWork"]
	n := int64(10)
	if tailEnabled {
		n = 1000
	}
	if got := m.call(fn, at, []any{n, int64(0)}); got != n*(n+1)/2 {
		t.Fatalf("tail reentry got %v", got)
	}
	steps := m.steps
	count := 0
	for local := m.compactFree; local != nil; local = local.next {
		count++
		if count > int(n)+1 || local.used != 0 || local.bindings != ([compactWidth]localBinding{}) {
			t.Fatal("retained arm bindings after tail/recursive return")
		}
	}
	if tailEnabled && count != 1 {
		t.Fatalf("tail reentry used %d frames", count)
	}
	fn.compactLocals = false
	m.steps = 0
	if got := m.call(fn, at, []any{n, int64(0)}); got != n*(n+1)/2 || m.steps != steps {
		t.Fatalf("map parity %v, steps %d != %d", got, m.steps, steps)
	}
}

func BenchmarkBindingAwareMatch(b *testing.B) {
	b.Run("warm", func(b *testing.B) {
		run, m := benchRunnerWithMachine(b, bindingAwareMatchProgram)
		if got := run(); got != int64(71) {
			b.Fatal(got)
		}
		steps := m.steps
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			run()
		}
		b.StopTimer()
		b.ReportMetric(float64(steps), "steps/op")
	})
	b.Run("cold", func(b *testing.B) {
		entry := filepath.Join(b.TempDir(), "main.nutria")
		if err := os.WriteFile(entry, []byte(bindingAwareMatchProgram), 0600); err != nil {
			b.Fatal(err)
		}
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			if err := Run(entry, io.Discard); err != nil {
				b.Fatal(err)
			}
		}
	})
}

// Isolate guard and Result binding overhead from the mixed workload. The
// arguments are pre-boxed and the failure already exists before timing.
func BenchmarkBindingAwareArm(b *testing.B) {
	for _, tc := range []struct {
		name, program string
		arg, want     any
	}{
		{"typedGuard", `pkg main
fun Work(n) { match n { case Int(value) if value < 0 -> return 0; case Int(value) -> return value; else -> return 0 } }
fun Main() {}`, int64(7), int64(7)},
		{"resultSuccess", `pkg main
fun Work(r) { match r { ok(value) -> return value; err(code, message) -> return message } }
fun Main() {}`, inputResult{value: int64(7)}, int64(7)},
		{"resultFailure", `pkg main
fun Work(r) { match r { ok(value) -> return value; err(code, message) -> return message } }
fun Main() {}`, inputResult{failure: &inputFailure{code: "oops", message: "bad"}}, "bad"},
	} {
		b.Run(tc.name, func(b *testing.B) {
			run, m := benchRunnerWithMachine(b, tc.program)
			args := []any{tc.arg}
			if got := run(args...); got != tc.want {
				b.Fatal(got)
			}
			steps := m.steps
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				run(args...)
			}
			b.StopTimer()
			b.ReportMetric(float64(steps), "steps/op")
		})
	}
}

func TestCompactMatchBindingAwareAggregateIdentity(t *testing.T) {
	entry := source(t, t.TempDir(), "main.nutria", `pkg main
fun ByType(value) {
    match value { case Dict(bound) -> return bound; case List(bound) -> return bound; else -> return null }
}
fun ByResult(value) {
    match value { ok(bound) -> return bound; err(_, _) -> return null }
}
fun Main() {}
`)
	var m machine
	pkg, at := m.preparePackage(entry, io.Discard, false)
	dict := newOrdered(false)
	list := &list{boxed: []any{int64(1)}}
	for _, value := range []any{dict, list} {
		for _, tc := range []struct {
			name string
			arg  any
		}{{"ByType", value}, {"ByResult", inputResult{value: value}}} {
			if fn := pkg.funcs[tc.name]; !fn.compactLocals || m.call(fn, at, []any{tc.arg}) != value {
				t.Fatalf("%s did not return the original aggregate", tc.name)
			}
		}
	}
}
