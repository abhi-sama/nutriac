package compiler

import (
	"bytes"
	"io"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/nutria-lang/nutriac/token"
)

const compactMatchWork = `pkg main
import core/result
enum State { Idle, Running }
fun Describe(state: State) String {
    match state { case State.Idle -> return "idle"; case State.Running -> return "running" }
}
fun Work() Int {
    let total = 0
    let xs = [1]
    for i := 0..4 {
        match i {
            case 0 -> continue
            case 4 -> break
            case Int(n) if n < 3 -> total += n
            else -> xs[0] += i
        }
    }
    match (true, State.Running) { case (true, State.Running) if true -> total += 10; else -> total += 100 }
    match result.Success(2) { ok(n) -> total += n; err(code, message) -> Println(message) }
    match result.Failure("oops", "message") { ok(n) -> total += 100; err(code, message) -> Println(code, message) }
    Println(Describe(State.Running), total, xs[0])
    return total + xs[0]
}
fun Main(){ Println(Work()) }
`

// Explicit equivalent spelling; replace only known one-statement arms in
// the pinned fixture, not user programs.
func compactMatchBlock() string {
	return strings.NewReplacer(
		`-> return "idle"`, `{ return "idle" }`, `-> return "running"`, `{ return "running" }`,
		`-> continue`, `{ continue }`, `-> break`, `{ break }`,
		`-> total += n`, `{ total += n }`, `-> xs[0] += i`, `{ xs[0] += i }`,
		`-> total += 100`, `{ total += 100 }`, `-> total += 10`, `{ total += 10 }`,
		`-> Println(message)`, `{ Println(message) }`, `-> Println(code, message)`, `{ Println(code, message) }`,
	).Replace(compactMatchWork)
}

func TestCompactMatchParity(t *testing.T) {
	var referenceSteps int
	var referenceOutput string
	var refEffect any
	for i, program := range []string{compactMatchBlock(), compactMatchWork} {
		root := t.TempDir()
		entry := source(t, root, "main.nutria", program)
		if d := Check(entry, nil).Diagnostics; len(d) != 0 {
			t.Fatal(d)
		}
		var out bytes.Buffer
		m := machine{root: root, extension: ".nutria", out: &out, loaded: map[string]*module{}, loading: map[string]bool{}}
		at := token.Pos{File: entry, Line: 1, Column: 1}
		v := m.call(m.load(filepath.Dir(entry), at).funcs["Work"], at, nil)
		if v != int64(19) || out.String() != "oops message\nrunning 15 4\n" {
			t.Fatalf("got %v, %q", v, out.String())
		}
		effects, c := InspectEffects(entry)
		if len(c.Diagnostics) != 0 {
			t.Fatal(c.Diagnostics)
		}
		if i == 0 {
			referenceSteps = m.steps
			referenceOutput = out.String()
			refEffect = effects.Entry
		} else if m.steps != referenceSteps || out.String() != referenceOutput || !reflect.DeepEqual(effects.Entry, refEffect) {
			t.Fatalf("parity steps: %d vs %d; effects %v vs %v", m.steps, referenceSteps, effects.Entry, refEffect)
		}
		for _, vm := range []bool{false, true} {
			if vm && !ExperimentalVMAvailable {
				continue
			}
			out.Reset()
			if err := RunWithOptions(entry, &out, RunOptions{ExperimentalBytecode: vm}); err != nil || out.String() != referenceOutput+"19\n" {
				t.Fatalf("vm=%v: %q %v", vm, out.String(), err)
			}
		}
	}
}

func TestCompactMatchDiagnostics(t *testing.T) {
	for _, tc := range []struct{ program, code string }{
		{`pkg main
fun Main(){ match 1 { case Int(n) -> Println(n); else -> Println(n) } }`, token.UndefinedName},
		{`pkg main
fun Main(){ match 1 { case Int -> Println(1); case 1 -> Println(2); else -> Println(3) } }`, token.InvalidMatch},
		{`pkg main
fun Work(n) Int { match n { case Int -> return "x"; else -> return 1 } }
fun Main(){ Println(Work(1)) }`, token.ReturnContractMismatch},
		{`pkg main
fun Main(){ match 1 { case Int -> return 5; else -> return } }`, token.InvalidMainReturn},
	} {
		path := source(t, t.TempDir(), "main.nutria", tc.program)
		d := Check(path, nil).Diagnostics
		if len(d) == 0 || d[0].Code != tc.code || !d[0].Range.Valid() {
			t.Fatalf("want %s got %+v", tc.code, d)
		}
		if err := Run(path, io.Discard); err == nil {
			t.Fatalf("invalid program ran: %s", tc.program)
		}
	}
}

func BenchmarkCompactMatch(b *testing.B) {
	for _, tc := range []struct{ name, program string }{{"block", compactMatchBlock()}, {"arrow", compactMatchWork}} {
		b.Run("parse/"+tc.name, func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				if _, err := Parse("match.nutria", tc.program); err != nil {
					b.Fatal(err)
				}
			}
		})
		b.Run("eval/"+tc.name, func(b *testing.B) {
			run, m := benchRunnerWithMachine(b, tc.program)
			if got := run(); got != int64(19) {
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
	}
}

func TestCompactMatchArmDefinition(t *testing.T) {
	const src = "pkg main\nfun Main() {\n    match 0 {\n        case Int(n) -> Println(n)\n        else -> Println(0)\n    }\n}\n"
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	entry := source(t, root, "main.nutria", "pkg main\nfun Main(){}")
	got := FindDefinition(entry, map[string]string{entry: src}, entry, token.Point{Line: 4, Column: 32})
	if got == nil || got.File != entry || got.Range != (token.Span{4, 18, 4, 19}) {
		t.Fatalf("definition = %+v", got)
	}
}
