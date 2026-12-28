package compiler

import (
	"bytes"
	"fmt"
	"io"
	"runtime"
	"strings"
	"testing"

	"github.com/nutria-lang/nutriac/ast"
	"github.com/nutria-lang/nutriac/token"
)

func TestMembershipSemantics(t *testing.T) {
	const program = `pkg main
fun Main() {
 Println(3 in [1, 3, "3"], "3" !in [1, 3])
 Println(3 in (1, 3), 2 !in (1, 3))
 Println("a" in {"a": null}, "b" !in {"a": null})
 Println(3 in {1, 3}, 8 !in {1, 3})
 Println("tr" in "Nutria", "" in "Nutria", "é" in "café")
 Println(7 in 1..10..2, 8 !in 1..10..2)
 Println(1 in 3..1..-2, 2 !in 3..1..-2)
 Println(2 in 1..<3, 3 !in 1..<3, 1 !in 3..<1)
 Println(-9223372036854775808 in -9223372036854775808..9223372036854775807..2)
 Println(9223372036854775806 in -9223372036854775808..9223372036854775807..2)
 Println(9223372036854775807 !in -9223372036854775808..9223372036854775807..2)
 Println(-1 in 9223372036854775807..-9223372036854775808..-9223372036854775808)
 Println(1 + 2 in [3] && (4 !in [3]), !(3 in [4]))
 Println(1 in [1] == true, (1 < 2) in [true])
 Println(Find())
}
fun Find() Bool { return 3 in [3] }
`
	path := source(t, t.TempDir(), "main.nutria", program)
	const want = "true true\ntrue true\ntrue true\ntrue true\ntrue true true\ntrue true\ntrue true\ntrue true true\ntrue\ntrue\ntrue\ntrue\ntrue true\ntrue true\ntrue\n"
	if d := Check(path, nil).Diagnostics; len(d) != 0 {
		t.Fatal(d)
	}
	for _, vm := range []bool{false, true} {
		if vm && !ExperimentalVMAvailable {
			continue
		}
		var out bytes.Buffer
		if err := RunWithOptions(path, &out, RunOptions{ExperimentalBytecode: vm}); err != nil || out.String() != want {
			t.Fatalf("vm=%v: got %q %v", vm, out.String(), err)
		}
	}
}

func TestMembershipDiagnostics(t *testing.T) {
	for _, tc := range []struct{ expr, want string }{
		{"1 in 1", "membership expects"},
		{"1 in \"x\"", "String membership"},
		{"1.0 in 0..<2", "range membership"},
		{"1 in 0..2.0", "range values must be integers"},
		{"[] in {1,2}", "dictionary keys and set elements"},
		{"true in [true] in [true]", "parenthesize"},
		{"1 < 2 in [true]", "parenthesize"},
		{"1 in [1] < 2", "parenthesize"},
		{"1 ! in [1]", "expected"},
		{"1 !/* gap */in [1]", "expected"},
		{"1 !index [1]", "expected"},
	} {
		t.Run(tc.expr, func(t *testing.T) {
			path := source(t, t.TempDir(), "main.nutria", "pkg main\nfun Main() { Println("+tc.expr+") }")
			d := Check(path, nil).Diagnostics
			if len(d) == 0 || !strings.Contains(d[0].Message, tc.want) || !d[0].Range.Valid() {
				t.Fatalf("check: %+v", d)
			}
		})
	}
}

func TestMembershipOrderAndFailure(t *testing.T) {
	path := source(t, t.TempDir(), "main.nutria", `pkg main
fun Left(){ Println("left"); return 2 }
fun Right(){ Println("right"); return [2] }
fun Main(){ Println(Left() in Right()) }
`)
	var out bytes.Buffer
	if err := Run(path, &out); err != nil || out.String() != "left\nright\ntrue\n" {
		t.Fatalf("%q %v", out.String(), err)
	}
	path = source(t, t.TempDir(), "main.nutria", `pkg main
fun Main(){ Println((1,2) in [(1,2),([],2)]) }
`)
	out.Reset()
	if err := Run(path, &out); err != nil || out.String() != "true\n" {
		t.Fatalf("%q %v", out.String(), err)
	}
	path = source(t, t.TempDir(), "main.nutria", `pkg main
fun Main(){ Println((1,2) !in [([],2),(1,2)]) }
`)
	if err := Run(path, io.Discard); err == nil || !strings.Contains(err.Error(), "does not support ==") {
		t.Fatalf("expected existing equality diagnostic, %v", err)
	}
}

func TestMembershipStepAccounting(t *testing.T) {
	at := token.Pos{Line: 1, Column: 1}
	e := &ast.Expr{At: at, Args: []*ast.Expr{{At: at}, {At: at}}}
	for _, tc := range []struct {
		value  any
		needle any
		steps  int
		want   bool
	}{
		{&list{boxed: []any{int64(1), int64(2), int64(3)}}, int64(1), 1, true},
		{&list{boxed: []any{int64(1), int64(2), int64(3)}}, int64(4), 3, false},
		{interval{0, 9223372036854775807, 2}, int64(4), 1, true},
		{strings.Repeat("x", 64), "z", 4, false},
	} {
		m := machine{}
		if got := m.membership(e, tc.needle, tc.value); got != tc.want || m.steps != tc.steps {
			t.Fatalf("%T: got %v / %d; want %v / %d", tc.value, got, m.steps, tc.want, tc.steps)
		}
	}
}

func TestMembershipEffects(t *testing.T) {
	path := source(t, t.TempDir(), "main.nutria", `pkg main
fun Left(){ Println("left"); return 2 }
fun Main(){ let _ = Left() in [2] }
fun Pure(x) Bool { return x in [2] }
`)
	report, c := InspectEffects(path)
	if len(c.Diagnostics) != 0 {
		t.Fatal(c.Diagnostics)
	}
	wantEffect(t, report.Entry, false, "stdout.write")
	p := findEffect(t, report, "Pure")
	wantEffect(t, p, false)
	if !p.MayFail {
		t.Fatal("membership must preserve may_fail")
	}
}

func BenchmarkMembership(b *testing.B) {
	items := make([]any, 1000)
	for i := range items {
		items[i] = int64(i)
	}
	xs := &list{boxed: items}
	for _, tc := range []struct {
		name   string
		needle int64
		want   bool
	}{{"first", 0, true}, {"middle", 500, true}, {"last", 999, true}, {"miss", 1000, false}} {
		for _, mode := range []struct{ name, body string }{{"operator", "return n in xs"}, {"loop", "for x := xs { if n == x { return true } }; return false"}} {
			b.Run(fmt.Sprintf("%s/%s", tc.name, mode.name), func(b *testing.B) {
				run := benchRunner(b, "pkg main\nfun Work(n,xs) Bool { "+mode.body+" }\n")
				if got := run(tc.needle, xs); got != tc.want {
					b.Fatal(got)
				}
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					run(tc.needle, xs)
				}
			})
		}
	}
}

func TestMembershipRuntimeBudgetAndProof(t *testing.T) {
	path := source(t, t.TempDir(), "main.nutria", `pkg main
fun Work(x, ys) Bool { return x in ys }
fun Main(){ Println(Work(2, "x")) }
`)
	if d := Check(path, nil).Diagnostics; len(d) != 0 {
		t.Fatal(d)
	}
	err := RunWithOptions(path, io.Discard, RunOptions{IncludeSource: true})
	d, ok := err.(*token.Diagnostic)
	if !ok || d.Code != token.InvalidValueType || !d.Range.Valid() || !strings.Contains(d.Message, "String membership") {
		t.Fatalf("%+v", err)
	}
	path = source(t, t.TempDir(), "main.nutria", `pkg main
fun Work() Int { return 1 in [1] }
fun Main(){}
`)
	if d := Check(path, nil).Diagnostics; len(d) != 1 || d[0].Code != token.ReturnContractMismatch {
		t.Fatalf("return proof: %+v", d)
	}
	path = source(t, t.TempDir(), "main.nutria", `pkg main
fun Main(){ Println(9223372036854775807 in -9223372036854775808..9223372036854775807) }
`)
	var out bytes.Buffer
	options := RunOptions{}
	if runtime.GOOS != "js" && runtime.GOOS != "wasip1" {
		options.MaxSteps = 30
	}
	if err := RunWithOptions(path, &out, options); err != nil || out.String() != "true\n" {
		t.Fatalf("constant range budget: %q %v", out.String(), err)
	}
}

func TestMembershipContextualIdentifier(t *testing.T) {
	path := source(t, t.TempDir(), "main.nutria", `pkg main
record Config { in: Bool }
fun identity(in) { return in }
fun in() { return true }
fun Main() {
    let cfg = Config { in: true }
    Println(cfg.in, !cfg.in, !in(), identity(1), 1 in [1], 2 !in [1])
    let in = [true]
    Println(!in[0], true in in, true !in in)
    for inValue := 1..2 { Println(inValue in 1..2) }
}`)
	if d := Check(path, nil).Diagnostics; len(d) != 0 {
		t.Fatal(d)
	}
	var out bytes.Buffer
	if err := Run(path, &out); err != nil || out.String() != "true false false 1 true true\nfalse true false\ntrue\ntrue\n" {
		t.Fatalf("%q %v", out.String(), err)
	}
}

func TestMembershipRangeFacts(t *testing.T) {
	for _, tc := range []struct{ body, want string }{
		{`let valid = 1..100; Println("hello" in valid)`, "range membership requires an Int"},
		{`let xs = 1..<4; let ys = xs; Println(false !in ys)`, "range membership requires an Int"},
		{`let xs = 1..2.0; Println(1 in xs)`, "range values must be integers"},
		{`let end = "x"; let xs = 1..<end; Println(1 in xs)`, "range values must be integers"},
		{`let step = false; let xs = 1..4..step; Println(1 in xs)`, "range values must be integers"},
		{`let xs = 1..4; let ys = xs; Println(2 in ys)`, ""},
		{`Println((1..2) in "abc")`, "String membership requires a String"},
		{`Println(1 in 1..(2..3))`, "range values must be integers"},
		{`let xs = 1..4; xs = ["s"]; Println("s" in xs)`, ""},
		{`let xs = 1..4; let ys = xs; xs = ["s"]; Println("s" in ys)`, "range membership requires an Int"},
		{`let xs = 1..4; if true { xs = ["s"] }; Println("s" in xs)`, ""},
		{`let xs = 1..4; Println(2 in xs)`, ""},
	} {
		path := source(t, t.TempDir(), "main.nutria", "pkg main\nfun Main(){ "+tc.body+" }")
		d := Check(path, nil).Diagnostics
		if tc.want == "" && len(d) == 0 {
			continue
		}
		if tc.want == "" || len(d) != 1 || d[0].Code != token.InvalidValueType || d[0].Message != tc.want || !d[0].Range.Valid() {
			t.Fatalf("%s: want %q, got %+v", tc.body, tc.want, d)
		}
	}
}

func TestMembershipIntFallback(t *testing.T) {
	path := source(t, t.TempDir(), "main.nutria", `pkg main
import datetime
fun Main() {
    let stamp = datetime.Parse("2026-12-19T00:00:00Z")
    Println(1 in [1.0, "1", true], 1 !in [0, 1], 1 in [0, 1, stamp])
    Println(1 !in [0, stamp, 1])
}`)
	var out bytes.Buffer
	err := Run(path, &out)
	if out.String() != "false false true\n" || err == nil || !strings.Contains(err.Error(), "timestamps do not support ==") {
		t.Fatalf("got %q, %v", out.String(), err)
	}
}

func TestMembershipStringOperandLimits(t *testing.T) {
	at := token.Pos{Line: 1, Column: 1}
	e := &ast.Expr{At: at, Args: []*ast.Expr{{At: at, Range: token.WordSpan(at, "needle")}, {At: token.Pos{Line: 1, Column: 10}, Range: token.Span{1, 10, 1, 19}}}}
	bound := strings.Repeat("é", sourceLimit/2)
	m := machine{}
	if !m.membership(e, "", bound) || m.steps != 0 {
		t.Fatal("empty needle at byte limit")
	}
	for i, operands := range [][2]string{{bound + "x", ""}, {"", bound + "x"}} {
		func() {
			defer func() {
				d, ok := recover().(*token.Diagnostic)
				if !ok || d.Code != token.InvalidValueType || d.Range != e.Args[i].Range {
					t.Fatalf("operand %d: %+v", i, d)
				}
			}()
			m.membership(e, operands[0], operands[1])
			t.Fatal("accepted oversized operand")
		}()
	}
}
