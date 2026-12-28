package compiler

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/nutria-lang/nutriac/token"
)

func TestScriptResultConstructors(t *testing.T) {
	const src = `pkg main
import (core/result, collections/list, strconv)
fun CheckAge(age: Int) Result {
    if age < 0 { return result.Failure("invalid_age", "Age must be positive") }
    return result.Success(age)
}
fun Main() {
    let xs = [1]
    let shared = result.Success(xs)
    list.Append(xs, 2)
    Println(result.Value(shared))
    match result.Success(null) {
        ok(value) { Println(value) }
        err(_, _) { Println("unexpected") }
    }
    let nested = result.Success(CheckAge(-1))
    match nested {
        ok(inner) {
            match inner {
                ok(_) { Println("unexpected") }
                err(code, message) { Println(code, message) }
            }
        }
        err(_, _) { Println("unexpected") }
    }
    Println(result.Value(CheckAge(42)))
    Println(result.Ok(result.Failure("not_found", "")))
    Println(result.Error(result.Failure("custom_2", "é\ntext")))
    Println(result.Code(strconv.TryParseInt("bad")))
    let _ = result.Success(1)
    let _ = result.Failure("ignored", "")
}`
	entry := source(t, t.TempDir(), "main.nutria", src)
	if ds := Check(entry, nil).Diagnostics; len(ds) != 0 {
		t.Fatal(ds)
	}
	const want = "[1, 2]\nnull\ninvalid_age Age must be positive\n42\nfalse\né\ntext\ninvalid_integer\n"
	for _, vm := range []bool{false, true} {
		if vm && !ExperimentalVMAvailable {
			continue
		}
		var out bytes.Buffer
		if err := RunWithOptions(entry, &out, RunOptions{ExperimentalBytecode: vm}); err != nil || out.String() != want {
			t.Fatalf("VM=%t: got %q, %v; want %q", vm, out.String(), err, want)
		}
	}
}

func TestScriptResultDiagnostics(t *testing.T) {
	for _, tc := range []struct {
		name, expression, marked, code string
		check                          bool
	}{
		{"empty code", `let _ = result.Failure("", "x")`, `""`, token.InvalidResultCode, true},
		{"uppercase", `let _ = result.Failure("Invalid", "x")`, `"Invalid"`, token.InvalidResultCode, true},
		{"dynamic invalid", `let _ = result.Failure(Identity("x__y"), "x")`, `Identity("x__y")`, token.InvalidResultCode, false},
		{"alias", `let f = result.Failure; let _ = f(Identity("bad code"), "x")`, `Identity("bad code")`, token.InvalidResultCode, false},
		{"wrong code kind", `let _ = result.Failure(42, "x")`, "42", token.InvalidValueType, true},
		{"wrong message kind", `let _ = result.Failure("bad", Identity(42))`, "Identity(42)", token.InvalidValueType, false},
		{"wrong arity", `let _ = result.Failure("bad")`, "(", token.ArgumentCount, true},
		{"success arity", `let _ = result.Success()`, "(", token.ArgumentCount, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := "pkg main\nimport core/result\nfun Identity(x) { return x }\nfun Main() { " + tc.expression + " }\n"
			entry := source(t, t.TempDir(), "main.nutria", src)
			assert := func(d *token.Diagnostic) {
				t.Helper()
				if d == nil || d.Code != tc.code || !d.Range.Valid() || d.Range[0] != d.Range[2] {
					t.Fatalf("wrong diagnostic: %+v", d)
				}
				line := []rune(strings.Split(src, "\n")[d.Range[0]-1])
				if got := string(line[d.Range[1]-1 : d.Range[3]-1]); got != tc.marked {
					t.Fatalf("span %v: got %q want %q", d.Range, got, tc.marked)
				}
			}
			ds := Check(entry, nil).Diagnostics
			if tc.check {
				if len(ds) != 1 {
					t.Fatal(ds)
				}
				assert(ds[0])
			} else if len(ds) != 0 {
				t.Fatal(ds)
			}
			for _, vm := range []bool{false, true} {
				if vm && !ExperimentalVMAvailable {
					continue
				}
				var d *token.Diagnostic
				err := RunWithOptions(entry, io.Discard, RunOptions{ExperimentalBytecode: vm})
				if !errors.As(err, &d) {
					t.Fatalf("VM=%t: %v", vm, err)
				}
				assert(d)
			}
		})
	}
}

func TestScriptResultCodeBoundary(t *testing.T) {
	for _, code := range []string{"a", "a0", "abc_12", "a_" + strings.Repeat("b", 62), strings.Repeat("a", 64)} {
		if !validResultCode(code) {
			t.Errorf("rejected %q", code)
		}
	}
	for _, code := range []string{"", "1a", "a_", "a__b", "_a", "a-b", "über", "a\x00", "a\xff", strings.Repeat("a", 65), strings.Repeat("a", 1<<20)} {
		if validResultCode(code) {
			t.Errorf("accepted invalid code length %d", len(code))
		}
	}
}

func TestScriptResultFailureAndDiscardParity(t *testing.T) {
	for _, tc := range []struct{ statement, code string }{
		{`result.Success(1)`, token.DiscardedResult},
		{`result.Failure("bad","")`, token.DiscardedResult},
		{`let _ = result.Success(fun() { return 1 })`, token.InvalidClosure},
		{`return result.Failure("bad","")`, token.InvalidMainReturn},
		{`return result.Success(null)`, token.InvalidMainReturn},
		{`let _ = result.Failure("bad", null)`, token.InvalidValueType},
	} {
		entry := source(t, t.TempDir(), "main.nutria", "pkg main\nimport core/result\nfun Main() { "+tc.statement+" }\n")
		var d *token.Diagnostic
		if err := Run(entry, io.Discard); !errors.As(err, &d) || d.Code != tc.code {
			t.Errorf("%s: %v", tc.statement, err)
		}
	}
}

func TestScriptResultBudgetAndREPL(t *testing.T) {
	at := token.Pos{File: "fixture", Line: 1, Column: 1}
	for _, tc := range []struct {
		fn   builtin
		args []any
	}{
		{resultSuccess, []any{nil}}, {resultFailure, []any{"bad", "message"}},
	} {
		m := &machine{}
		_ = tc.fn(m, at, tc.args)
		if m.steps != 1 {
			t.Fatalf("steps=%d", m.steps)
		}
		m = &machine{stepBudgetDelta: -DefaultRunSteps}
		_, failure := captureLeafEval(func() any { return tc.fn(m, at, tc.args) })
		if d, ok := failure.(*token.Diagnostic); !ok || d.Code != token.StepLimit || m.steps != 0 {
			t.Fatalf("budget: %v", failure)
		}
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		m = &machine{embedded: &embeddedRun{ctx: ctx, done: ctx.Done()}}
		_, failure = captureLeafEval(func() any { return tc.fn(m, at, tc.args) })
		if e, ok := failure.(embeddedCancellation); !ok || e.err != context.Canceled || m.steps != 0 {
			t.Fatalf("cancel: %v", failure)
		}
	}
	var out bytes.Buffer
	repl, err := NewREPL(t.TempDir(), &out)
	if err != nil {
		t.Fatal(err)
	}
	for _, stmt := range []string{"import core/result", `result.Success(null)`, `result.Failure("bad","message")`, `let r = result.Success([1, 2])`, `Println(result.Value(r))`} {
		if err := repl.Eval(stmt); err != nil {
			t.Fatalf("%s: %v", stmt, err)
		}
	}
	if got := out.String(); got != "<result ok>\n<result error: bad>\n[1, 2]\n" {
		t.Fatalf("output %q", got)
	}
}

func BenchmarkScriptResult(b *testing.B) {
	for _, tc := range []struct{ name, expression string }{
		{"Success", `result.Value(result.Success(i))`},
		{"Failure", `result.Code(result.Failure("invalid_age", "Age must be positive"))`},
		{"NativeSuccess", `result.Value(strconv.TryParseInt("42"))`},
		{"NativeFailure", `result.Code(strconv.TryParseInt("bad"))`},
	} {
		b.Run(tc.name, func(b *testing.B) {
			run, m := benchRunnerWithMachine(b, "pkg main\nimport (core/result, strconv)\nfun Work(i) { return "+tc.expression+" }\n")
			if got := run(int64(42)); got == nil {
				b.Fatal("unexpected null")
			}
			steps := m.steps
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				_ = run(int64(42))
			}
			b.StopTimer()
			b.ReportMetric(float64(steps), "steps/op")
		})
	}
}
