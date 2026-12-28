package compiler

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"testing"
)

// Pinned stage-one benchmark and regression fixture. The reused frame must
// account for ordinary declarations inside arms; named binding cases also
// exercise the follow-up eligibility change without changing this source.
const bindingFreeMatchProgram = `pkg main
import core/result
enum Phase { Waiting, Running }
fun NoLocals(n) Int {
    match n { case 1 -> return 10; else -> return 20 }
}
fun Work() Int {
    let total = 0
    for i := 0..4 {
        match i {
            case 0 -> continue
            case 4 -> break
            case Int(_) if false -> total += 1000
            case Int if i < 3 {
                let increment = i
                match (Phase.Running, increment) {
                    case (Phase.Running, _) if false -> total += 1000
                    case (Phase.Running, _) -> total += increment
                    else -> total += 1000
                }
            }
            else -> total += 10
        }
    }
    match Phase.Waiting {
        case Phase.Waiting { let increment = 5; total += increment }
        case Phase.Running -> total += 1000
        else -> total += 1000
    }
    match result.Success(2) { ok(_) -> total += 2; err(_, _) -> total += 1000 }
    match result.Failure("oops", "message") { ok(_) -> total += 1000; err(_, _) -> total += 3 }
    return total
}
fun Eight(n) Int {
    let total = 0
    match n {
        case 0 {
            let a = 1; let b = 2; let c = 3; let d = 4
            let e = 5; let f = 6; let g = 7
            total += a+b+c+d+e+f+g
        }
        else {
            let a = 8; let b = 9; let c = 10; let d = 11
            let e = 12; let f = 13; let g = 14
            total += a+b+c+d+e+f+g
        }
    }
    return total
}
fun Nine() Int {
    let total = 0
    match 1 {
        case 0 {
            let a = 1; let b = 2; let c = 3; let d = 4
            let e = 5; let f = 6; let g = 7; let h = 8
            total += a+b+c+d+e+f+g+h
        }
        else -> total += 9
    }
    return total
}
fun NamedType(n) Int {
    let total = 5
    match n { case Int(v) if v > 0 -> total += v; else -> total += 1 }
    return total
}
fun NamedResult() Int {
    match result.Success(2) { ok(_) -> return 2; err(code, _) -> return Len(code) }
}
fun NamedResultSuccess() Int {
    match result.Success(2) { ok(value) -> return value; err(_, _) -> return 0 }
}
fun NamedNested() Int {
    let total = 0
    match 1 {
        case 1 {
            match result.Failure("oops", "message") { ok(_) {} err(_, message) -> total += Len(message) }
        }
        else {}
    }
    return total
}
fun Captures() Int {
    let y = 2
    match 1 {
        case 1 { let f = fun(x) { return x + y }; return f(1) }
        else -> return 0
    }
}
fun Bad() Int {
    match 0 {
        case 0 { let xs = [1]; return xs[2] }
        else -> return 0
    }
}
fun BadGuard(n) Int {
    let a = [1]
    match n { case Int if n -> return 0; else -> return Len(a) }
}
fun Main() { Println(NoLocals(1), NoLocals(0), Work(), Eight(0), Eight(1), Nine(), NamedType(7), NamedType(0), NamedResult(), NamedResultSuccess(), NamedNested(), Captures()) }
`

func TestCompactMatchBindingFreeEligibility(t *testing.T) {
	entry := source(t, t.TempDir(), "main.nutria", bindingFreeMatchProgram)
	if d := Check(entry, nil).Diagnostics; len(d) != 0 {
		t.Fatal(d)
	}
	var m machine
	pkg, _ := m.preparePackage(entry, io.Discard, false)
	for _, name := range []string{"Work", "Eight", "Bad", "BadGuard", "NamedType", "NamedResult", "NamedResultSuccess", "NamedNested"} {
		if fn := pkg.funcs[name]; !fn.compactLocals || fn.noLocals {
			t.Fatalf("%s should use compact locals", name)
		}
	}
	if fn := pkg.funcs["NoLocals"]; fn.compactLocals || !fn.noLocals {
		t.Fatal("a match without any locals should elide scopes")
	}
	for _, name := range []string{"Nine", "Captures"} {
		if fn := pkg.funcs[name]; fn.compactLocals || fn.noLocals {
			t.Fatalf("%s should use ordinary scopes", name)
		}
	}
	var out bytes.Buffer
	for _, vm := range []bool{false, true} {
		if vm && !ExperimentalVMAvailable {
			continue
		}
		out.Reset()
		if err := RunWithOptions(entry, &out, RunOptions{ExperimentalBytecode: vm}); err != nil || out.String() != "10 20 23 28 77 9 12 6 2 2 7 3\n" {
			t.Fatalf("vm=%v: %q, %v", vm, out.String(), err)
		}
	}
}

// Compare the exact same source and diagnostic/step paths against the map
// evaluator with eligibility flags explicitly disabled on each function.
func TestCompactMatchBindingFreeParity(t *testing.T) {
	entry := source(t, t.TempDir(), "main.nutria", bindingFreeMatchProgram)
	var m machine
	pkg, at := m.preparePackage(entry, io.Discard, false)
	for _, tc := range []struct {
		name string
		args []any
		want any
		bad  bool
	}{
		{"NoLocals", []any{int64(1)}, int64(10), false},
		{"Work", nil, int64(23), false},
		{"Eight", []any{int64(0)}, int64(28), false},
		{"Bad", nil, nil, true},
		{"BadGuard", []any{int64(1)}, nil, true},
	} {
		fn := pkg.funcs[tc.name]
		run := func() (value any, err error, steps int) {
			m.steps = 0
			func() {
				defer m.captureDiagnostic(&err)
				value = m.call(fn, at, tc.args)
			}()
			return value, err, m.steps
		}
		value, err, steps := run()
		if value != tc.want || (err != nil) != tc.bad {
			t.Fatalf("%s: %v, %v", tc.name, value, err)
		}
		count := 0
		for scratch := m.compactFree; scratch != nil; scratch = scratch.next {
			count++
			if count > 1 || scratch.used != 0 || scratch.bindings != ([compactWidth]localBinding{}) {
				t.Fatalf("excess scratch or retained bindings after %s", tc.name)
			}
		}
		fn.compactLocals, fn.noLocals = false, false
		fallback, fallbackErr, fallbackSteps := run()
		if value != fallback || steps != fallbackSteps || (err == nil) != (fallbackErr == nil) || err != nil && err.Error() != fallbackErr.Error() {
			t.Fatalf("%s: %v/%v/%d vs map %v/%v/%d", tc.name, value, err, steps, fallback, fallbackErr, fallbackSteps)
		}
	}
}

// The same program and checks are compiled on the old and new engine. One
// warmed call exercises literal, enum, guarded tuple/type and ignored Result
// arms, both lexical scope exit and loop flow; compare cold prepare separately.
func BenchmarkBindingFreeMatch(b *testing.B) {
	b.Run("warm", func(b *testing.B) {
		run, m := benchRunnerWithMachine(b, bindingFreeMatchProgram)
		if got := run(); got != int64(23) {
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
		if err := os.WriteFile(entry, []byte(bindingFreeMatchProgram), 0600); err != nil {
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
