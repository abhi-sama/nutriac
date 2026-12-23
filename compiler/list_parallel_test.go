//go:build !nutria_experimental_typed_loop || nutria_experimental_parallel

package compiler

import (
	"bytes"
	"fmt"
	"io"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/nutria-lang/nutriac/token"
)

const parallelFixture = `pkg main
import (collections/list, collections/set, math, random, io/text)

fun Main() {}
fun Square(x: Int) Int { ret x*x }
fun Even(x: Int) Bool { ret x % 2 == 0 }
fun Local(x: Int) {
    let xs = []
    let alias = xs
    list.Append(alias, x)
    xs[0] += 2
    ret alias[0]
}
fun Draw(x: Int) {
    let gen = random.New(x)
    ret random.IntN(gen, 17)
}
fun Native(x: Int) {
    let words = text.Split("a,b,c", ",")
    let s = set.FromList(words)
    let _ = set.Add(s, "d")
    ret math.Sqrt(4.0) + math.ToFloat(x + Len(s))
}
fun Fail(x: Int) {
    if x == 1 {
        let n = 0
        for i := 0..<10 { n += i }
        ret n / 0
    }
    if x == 2 { ret "bad" + x }
    ret x*2
}
fun Uneven(x: Int) {
    let n = 0
    for i := 0..<x { n += i }
    ret n
}
fun PredicateFail(x: Int) {
    if x == 1 { ret 1 }
    ret x > 0
}
fun BadOutput(x: Int) { ret [x] }
fun Noisy(x: Int) { Println(x); ret x }
fun NoisyDeep(x: Int) { ret Noisy(x) }
fun UnreachableEffect(x: Int) { if false { Println(x) }; ret x }
fun Unknown(x: Int) { let callback = Square; if x > 0 { callback = Noisy }; ret callback(x) }
fun Change(x) { x[0] = 9; ret 1 }
fun AppendSource(x) { list.Append(x, 8); ret 1 }
fun PopSource(x) { ret list.Pop(x) }
fun Nested(x: Int) {
    let values = list.ParallelMap([x, x+1], Square)
    ret values[0]
}
`

func parallelMachine(t *testing.T, program string) (*machine, *module, token.Pos) {
	t.Helper()
	path := source(t, t.TempDir(), "main.nutria", program)
	m := &machine{}
	pkg, at := m.preparePackage(path, io.Discard, false)
	return m, pkg, at
}

func attemptTransform(m *machine, at token.Pos, args []any, filter, parallel bool) (value *list, err error) {
	defer m.captureDiagnostic(&err)
	value = transformList(filter, parallel)(m, at, args).(*list)
	return
}

func TestParallelMapFilterParity(t *testing.T) {
	m, pkg, at := parallelMachine(t, parallelFixture)
	for _, name := range []string{"Square", "Even", "Local", "Draw", "Native", "Nested"} {
		t.Run(name, func(t *testing.T) {
			filter := name == "Even"
			xs := &list{items: []any{int64(3), int64(2), int64(1), int64(2), int64(4), int64(0)}}
			original := append([]any(nil), xs.items...)
			fn := pkg.funcs[name]
			m.steps = 0
			want, err := attemptTransform(m, at, []any{xs, fn}, filter, false)
			if err != nil {
				t.Fatal(err)
			}
			steps := m.steps
			for _, workers := range []int{1, 2, 4, 8} {
				m.steps, m.parallelWorkers, m.parallelRuns, m.parallelReplays = 0, workers, 0, 0
				got, err := attemptTransform(m, at, []any{xs, fn}, filter, true)
				if err != nil || !reflect.DeepEqual(want.items, got.items) || m.steps != steps {
					t.Fatalf("workers %d got=%v want=%v err=%v steps=%d/%d", workers, got, want, err, m.steps, steps)
				}
				wantRuns := 1
				if runtime.GOOS == "js" || runtime.GOOS == "wasip1" {
					wantRuns = 0
				}
				if m.parallelRuns != wantRuns || m.parallelReplays != 0 || xs.mapping != 0 || !reflect.DeepEqual(xs.items, original) {
					t.Fatalf("runs=%d replays=%d source=%v", m.parallelRuns, m.parallelReplays, xs)
				}
				if len(got.items) > 0 {
					got.items[0] = int64(999)
				}
				if !reflect.DeepEqual(xs.items, original) {
					t.Fatal("output aliases source storage")
				}
			}
		})
	}
}

func TestParallelErrorAndBudgetParity(t *testing.T) {
	m, pkg, at := parallelMachine(t, parallelFixture)
	for _, name := range []string{"Fail", "Uneven", "PredicateFail", "Square"} {
		fn := pkg.funcs[name]
		filter := name == "PredicateFail"
		xs := &list{items: []any{int64(3), int64(1), int64(2), int64(10)}}
		// Sweep across argument, allocation, callback and later-input budgets.
		for budget := 1; budget <= 190; budget++ {
			m.steps, m.stepBudgetDelta = 0, budget-DefaultRunSteps
			want, wantErr := attemptTransform(m, at, []any{xs, fn}, filter, false)
			wantSteps := m.steps
			for _, workers := range []int{1, 2, 4, 8} {
				m.steps, m.parallelWorkers = 0, workers
				got, gotErr := attemptTransform(m, at, []any{xs, fn}, filter, true)
				if !reflect.DeepEqual(wantErr, gotErr) || !reflect.DeepEqual(want, got) || m.steps != wantSteps || xs.mapping != 0 {
					t.Fatalf("%s budget=%d workers=%d got=%v/%v/%d want=%v/%v/%d", name, budget, workers, got, gotErr, m.steps, want, wantErr, wantSteps)
				}
			}
		}
	}
}

func TestParallelRejectsImpureUnknownAndNonScalar(t *testing.T) {
	m, pkg, at := parallelMachine(t, parallelFixture)
	var out bytes.Buffer
	m.out = &out
	for _, name := range []string{"Noisy", "NoisyDeep", "UnreachableEffect", "Unknown", "Change"} {
		for _, items := range [][]any{nil, {int64(2)}} {
			xs := &list{items: items}
			m.parallelRuns = 0
			_, err := attemptTransform(m, at, []any{xs, pkg.funcs[name]}, false, true)
			if err == nil || !strings.Contains(err.Error(), "provably pure") || m.parallelRuns != 0 || out.Len() != 0 {
				t.Fatalf("%s: err=%v runs=%d output=%q", name, err, m.parallelRuns, out.String())
			}
		}
	}
	_, err := attemptTransform(m, at, []any{&list{items: []any{&list{}}}, pkg.funcs["Square"]}, false, true)
	if err == nil || !strings.Contains(err.Error(), "scalar input") {
		t.Fatal(err)
	}
	_, err = attemptTransform(m, at, []any{&list{items: []any{int64(2)}}, pkg.funcs["BadOutput"]}, false, true)
	if err == nil || !strings.Contains(err.Error(), "return a scalar") {
		t.Fatal(err)
	}
	// The runtime guard still prevents output if a static proof is invalid.
	m.parallelProofs().pure[pkg.funcs["Noisy"].decl.Name.At] = true
	_, err = attemptTransform(m, at, []any{&list{items: []any{int64(2)}}, pkg.funcs["Noisy"]}, false, true)
	if err == nil || !strings.Contains(err.Error(), "worker isolation") || out.Len() != 0 {
		t.Fatalf("guard err=%v out=%s", err, &out)
	}
}

func TestMapFilterSourceProtection(t *testing.T) {
	m, pkg, at := parallelMachine(t, parallelFixture)
	for _, name := range []string{"Change", "AppendSource", "PopSource"} {
		xs := &list{}
		xs.items = []any{xs}
		for _, filter := range []bool{false, true} {
			_, err := attemptTransform(m, at, []any{xs, pkg.funcs[name]}, filter, false)
			if err == nil || !strings.Contains(err.Error(), "source list during Map/Filter") || xs.mapping != 0 || len(xs.items) != 1 || xs.items[0] != xs {
				t.Fatalf("%s: err=%v mapping=%d", name, err, xs.mapping)
			}
		}
	}
}

func TestParallelClosuresCLI(t *testing.T) {
	path := source(t, t.TempDir(), "main.nutria", `pkg main
import collections/list
fun Main() {
    let factor = 3
    let xs = [1, 3, 2, 3]
    let f = fun(x) { ret x * factor }
    Println(list.Map(xs, f))
    Println(list.ParallelMap(xs, f))
    Println(list.ParallelFilter(xs, fun(x) { ret x > 1 }))
    Println(list.Filter(xs, fun(x) { ret x > 1 }))
    Println(list.ParallelMap([], f))
}
`)
	var out bytes.Buffer
	err := Run(path, &out)
	if err != nil || out.String() != "[3, 9, 6, 9]\n[3, 9, 6, 9]\n[3, 2, 3]\n[3, 2, 3]\n[]\n" {
		t.Fatalf("err=%v output=%q", err, &out)
	}
}

func BenchmarkListParallelExperiment(b *testing.B) {
	for _, width := range []int{32, 256, 2048, 8192} {
		for _, work := range []int{0, 16, 128} {
			if width*work > 650000 {
				continue
			}
			src := fmt.Sprintf(`pkg main
import collections/list
fun Main() {}
fun Compute(x: Int) Int {
    let n = x
    for i := 0..<%d { n = (n*3 + i) %% 997 }
    ret n
}
fun Predicate(x: Int) Bool {
    ret Compute(x) %% 2 == 0
}
`, work)
			run, m := benchRunnerWithMachine(b, src+"fun Work() {}\n")
			_ = run
			var pkg *module
			for _, p := range m.loaded {
				pkg = p
			}
			if pkg == nil {
				b.Fatal("no package")
			}
			input := &list{items: make([]any, width)}
			for i := range input.items {
				input.items[i] = int64(i)
			}
			at := pkg.funcs["Compute"].decl.Name.At
			// Warm the proof cache, then measure execution separately.
			m.parallelProofs()
			for _, filter := range []bool{false, true} {
				name := "Map"
				fn := pkg.funcs["Compute"]
				if filter {
					name = "Filter"
					fn = pkg.funcs["Predicate"]
				}
				args := []any{input, fn}
				m.steps = 0
				m.stepBudgetDelta = MaxRunSteps - DefaultRunSteps
				baseline, err := attemptTransform(m, at, args, filter, false)
				if err != nil {
					b.Fatal(err)
				}
				steps := m.steps
				for _, workers := range []int{0, 1, 2, 4, 8} {
					workers := workers
					b.Run(fmt.Sprintf("%s/%d-items/%d-work/%d-workers", name, width, work, workers), func(b *testing.B) {
						m.parallelWorkers = workers
						v := transformList(filter, workers != 0)
						m.steps, m.parallelReplays = 0, 0
						got := v(m, at, args).(*list)
						if !reflect.DeepEqual(got.items, baseline.items) || m.steps != steps || m.parallelReplays != 0 {
							b.Fatalf("not equivalent: steps %d/%d replay %d", m.steps, steps, m.parallelReplays)
						}
						b.ReportAllocs()
						b.ResetTimer()
						for i := 0; i < b.N; i++ {
							m.steps = 0
							_ = v(m, at, args)
						}
						b.StopTimer()
						b.ReportMetric(float64(steps), "steps/op")
						if m.parallelReplays != 0 {
							b.Fatal("benchmark silently replayed")
						}
					})
				}
			}
		}
	}
}

func TestParallelSharedBudgetSuccess(t *testing.T) {
	m, pkg, at := parallelMachine(t, parallelFixture)
	args := []any{&list{items: []any{int64(80), int64(0), int64(0), int64(0)}}, pkg.funcs["Uneven"]}
	want, err := attemptTransform(m, at, args, false, false)
	if err != nil {
		t.Fatal(err)
	}
	steps := m.steps
	m.steps, m.stepBudgetDelta, m.parallelWorkers = 0, steps-DefaultRunSteps, 4
	got, err := attemptTransform(m, at, args, false, true)
	if err != nil || !reflect.DeepEqual(want, got) || m.steps != steps || m.parallelReplays != 0 {
		t.Fatalf("got=%v err=%v steps=%d/%d replays=%d", got, err, m.steps, steps, m.parallelReplays)
	}
}

func TestParallelImportedRecursiveScalarCallback(t *testing.T) {
	root := t.TempDir()
	source(t, root, "helper/helper.nutria", `pkg helper
fun Sum(n: Int) Int {
    if n <= 0 { ret 0 }
    ret n + Sum(n-1)
}
`)
	path := source(t, root, "main.nutria", `pkg main
import (collections/list, helper)
enum State { Ready, Done }
fun Identity(x) { ret x }
fun Main() {
    let values = [10, 4, 3, 0]
    Println(list.Map(values, helper.Sum))
    Println(list.ParallelMap(values, helper.Sum))
    let mixed = [State.Ready, "a", null, 1, 2.0, true]
    Println(list.ParallelMap(mixed, Identity))
}
`)
	var out bytes.Buffer
	if err := Run(path, &out); err != nil || !strings.HasPrefix(out.String(), "[55, 10, 6, 0]\n[55, 10, 6, 0]\n") {
		t.Fatalf("err=%v out=%q", err, &out)
	}
}

func TestParallelEffectInspectorIncludesCallbacks(t *testing.T) {
	r := inspectFixture(t, `pkg main
import collections/list
fun Noisy(x) { Println(x); ret x }
fun Pure(x) { ret x }
fun Main() {
    let _ = list.Map([1], Noisy)
    let _ = list.ParallelMap([1], Pure)
}
fun Unknown(f) { let _ = list.Filter([1], f) }
`)
	wantEffect(t, r.Entry, false, "stdout.write")
	wantEffect(t, findEffect(t, r, "Unknown"), true)
}

func TestParallelNativeTestBlock(t *testing.T) {
	path := source(t, t.TempDir(), "main.nutria", `pkg main
import (collections/list, core/test)
fun Main() {}
test "parallel" {
    let mult = 2
    let out = list.ParallelMap([3,4], fun(x) { ret x * mult })
    test.Equal(out[0], 6)
    test.Equal(out[1], 8)
}
`)
	if err := RunTest(path, "parallel", io.Discard); err != nil {
		t.Fatal(err)
	}
}

func TestParallelImmutableRegexCapture(t *testing.T) {
	path := source(t, t.TempDir(), "main.nutria", `pkg main
import (collections/list, regex)
fun Main() {
    let pattern = regex.Compile("^ERR")
    let predicate = fun(s) { ret regex.Match(pattern, s) }
    pattern = regex.Compile("^INFO")
    let lines = ["ERR a", "INFO b", "ERR c", "INFO d", "ERR e"]
    Println(list.Filter(lines, predicate))
    Println(list.ParallelFilter(lines, predicate))
}
`)
	if diagnostics := Check(path, nil).Diagnostics; len(diagnostics) != 0 {
		t.Fatalf("check diagnostics: %v", diagnostics)
	}
	var out bytes.Buffer
	if err := Run(path, &out); err != nil {
		t.Fatal(err)
	}
	if lines := strings.Split(strings.TrimSpace(out.String()), "\n"); len(lines) != 2 || lines[0] != lines[1] || !strings.Contains(lines[0], "ERR e") || strings.Contains(lines[0], "INFO") {
		t.Fatalf("unexpected result: %q", out.String())
	}
}

func TestParallelExactBudgetSkew(t *testing.T) {
	m, pkg, at := parallelMachine(t, parallelFixture)
	input := &list{items: make([]any, 128)}
	for i := range input.items {
		input.items[i] = int64(0)
		if i >= 96 {
			input.items[i] = int64(512)
		}
	}
	args := []any{input, pkg.funcs["Uneven"]}
	want, err := attemptTransform(m, at, args, false, false)
	if err != nil {
		t.Fatal(err)
	}
	steps := m.steps
	for _, workers := range []int{1, 2, 4, 8} {
		for i := 0; i < 8; i++ {
			m.steps, m.parallelReplays, m.parallelDiscardedSteps, m.parallelWorkers = 0, 0, 0, workers
			m.stepBudgetDelta = steps - DefaultRunSteps
			got, err := attemptTransform(m, at, args, false, true)
			if err != nil || !reflect.DeepEqual(want, got) || m.steps != steps || m.parallelReplays != 0 || m.parallelDiscardedSteps != 0 {
				t.Fatalf("worker count %d: err=%v steps=%d/%d replays=%d discarded=%d", workers, err, m.steps, steps, m.parallelReplays, m.parallelDiscardedSteps)
			}
		}
	}
}

func TestParallelNativeChargeBudgetParity(t *testing.T) {
	m, pkg, at := parallelMachine(t, `pkg main
import (collections/list, regex)
fun Main() {}
fun Match(s: String) Bool {
    ret regex.Match(regex.Compile("a{128}"),s)
}
`)
	xs := &list{items: []any{strings.Repeat("a", 512), strings.Repeat("x", 256), strings.Repeat("a", 128), "no"}}
	args := []any{xs, pkg.funcs["Match"]}
	_, err := attemptTransform(m, at, args, true, false)
	if err != nil {
		t.Fatal(err)
	}
	complete := m.steps
	for _, limit := range []int{1, 128, 256, 512, complete - 1, complete, complete + 1} {
		m.steps, m.stepBudgetDelta = 0, limit-DefaultRunSteps
		want, wantErr := attemptTransform(m, at, args, true, false)
		wantSteps := m.steps
		for _, workers := range []int{1, 2, 4, 8} {
			m.steps, m.parallelReplays, m.parallelDiscardedSteps, m.parallelWorkers = 0, 0, 0, workers
			got, gotErr := attemptTransform(m, at, args, true, true)
			if !reflect.DeepEqual(want, got) || fmt.Sprint(wantErr) != fmt.Sprint(gotErr) || m.steps != wantSteps || m.parallelDiscardedSteps > limit {
				t.Fatalf("limit=%d workers=%d: got=%v/%v wanted=%v/%v steps=%d/%d", limit, workers, got, gotErr, want, wantErr, m.steps, wantSteps)
			}
			if wantErr == nil && m.parallelReplays != 0 {
				t.Fatalf("sufficient native budget unexpectedly replayed: %d", limit)
			}
		}
	}
}

// A worker isolation denial is speculative until the source-order oracle
// reaches it. Earlier guest errors, and their exact charges, take priority.
func TestParallelIsolationErrorOrder(t *testing.T) {
	m, pkg, at := parallelMachine(t, parallelFixture+`
fun GuardFailure(x: Int) Int {
    if x == 0 { return 1 / 0 }
    Println(x)
    return x
}
`)
	var out bytes.Buffer
	m.out = &out
	fn := pkg.funcs["GuardFailure"]
	m.parallelProofs().pure[fn.decl.Name.At] = true // deliberately corrupt proof
	for _, xs := range []*list{
		{items: []any{int64(0), int64(1)}},
		{items: []any{int64(1), int64(0)}},
	} {
		args := []any{xs, fn}
		m.steps, m.parallelWorkers = 0, -1
		want, wantErr := attemptTransform(m, at, args, false, true)
		steps := m.steps
		if want != nil || wantErr == nil {
			t.Fatal("expected a guarded serial error")
		}
		for _, workers := range []int{2, 4, 8} {
			m.steps, m.parallelWorkers, m.parallelRuns, m.parallelReplays, m.parallelDiscardedSteps = 0, workers, 0, 0, 0
			got, err := attemptTransform(m, at, args, false, true)
			if !reflect.DeepEqual(wantErr, err) || got != nil || m.steps != steps || out.Len() != 0 || xs.mapping != 0 || m.parallelWorker {
				t.Fatalf("workers=%d err=%v/%v steps=%d/%d output=%q", workers, err, wantErr, m.steps, steps, out.String())
			}
			if m.parallelRuns != 0 && m.parallelReplays != 1 {
				t.Fatalf("worker denial/error was not replayed: %d", m.parallelReplays)
			}
		}
	}
}

func TestParallelDefaultCheckerAndCompletion(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	entry := source(t, root, "main.nutria", `pkg main
import collections/list
fun Square(x: Int) Int { return x*x }
fun Keep(x: Int) Bool { return x > 0 }
fun Main() {
    let xs = [1, 2, 3]
    Println(list.Map(xs, Square))
    Println(list.Filter(xs, Keep))
    Println(list.ParallelMap(xs, Square))
    Println(list.ParallelFilter(xs, Keep))
}
`)
	if d := Check(entry, nil).Diagnostics; len(d) != 0 {
		t.Fatalf("default checker rejected collection exports: %v", d)
	}
	var out bytes.Buffer
	if err := Run(entry, &out); err != nil || out.String() != "[1, 4, 9]\n[1, 2, 3]\n[1, 4, 9]\n[1, 2, 3]\n" {
		t.Fatalf("default script: output=%q err=%v", out.String(), err)
	}
	for _, tc := range []struct {
		prefix string
		want   []string
	}{
		{"Par", []string{"ParallelFilter", "ParallelMap"}},
		{"M", []string{"Map"}},
		{"F", []string{"Filter"}},
	} {
		src, at := completionCaret(t, "pkg main\nimport collections/list\nfun Main() {\n    list."+tc.prefix+"|\n}\n")
		got := Complete(entry, map[string]string{entry: src}, entry, at)
		var names []string
		for _, item := range got.Items {
			names = append(names, item.Name)
		}
		if !reflect.DeepEqual(names, tc.want) {
			t.Fatalf("prefix=%s completions=%v want=%v", tc.prefix, names, tc.want)
		}
	}
}

func TestParallelDefaultREPLBoundary(t *testing.T) {
	var out bytes.Buffer
	r, err := NewREPL(t.TempDir(), &out)
	if err != nil {
		t.Fatal(err)
	}
	for _, src := range []string{
		"import collections/list",
		"fun Square(x: Int) Int { return x*x }",
		"Println(list.Map([1, 2, 3], Square))",
	} {
		more, err := r.SubmitInteractive(src, "", nil)
		if more || err != nil {
			t.Fatalf("REPL %s: more=%v err=%v", src, more, err)
		}
	}
	if out.String() != "[1, 4, 9]\n" {
		t.Fatalf("REPL output: %q", out.String())
	}
	if more, err := r.SubmitInteractive("list.ParallelMap([1, 2, 3], Square)", "", nil); more || err == nil || !strings.Contains(err.Error(), "only in script runs") {
		t.Fatalf("REPL parallel denial: more=%v err=%v", more, err)
	}
}
