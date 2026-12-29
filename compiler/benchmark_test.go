package compiler

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"testing"

	"github.com/nutria-lang/nutriac/token"
)

const benchmarkFixtureDir = "testdata/benchmarks/v1"

const saleOutput = "{\"orders\":3,\"total_cents\":1999}\n"

func BenchmarkNutria(b *testing.B) {
	b.Run("ParseSalesReport", benchParseSalesReport)
	b.Run("EvalLoopCalls", benchEvalLoopCalls)
	b.Run("EvalFractal128", benchEvalFractal)
	b.Run("EvalWordCount1001", benchEvalWordCount)
	b.Run("StreamGlobFilter25000", benchStreamGlobFilter)
	b.Run("EvalRankRows1024", benchEvalRankRows)
	b.Run("RunSalesReport", benchRunSalesReport)
	b.Run("EvalReviewPolicyStep", func(b *testing.B) { benchReviewPolicyStep(b, false) })
	b.Run("EvalReviewPolicy4096", func(b *testing.B) { benchReviewPolicyMixed(b, false) })
	b.Run("RunReviewPolicy4096", func(b *testing.B) { benchRunReviewPolicy(b, false) })
	b.Run("CLIHello", benchCLIHello)
}

func benchParseSalesReport(b *testing.B) {
	files := []string{"main.nutria", "summary.nutria", "report/total.nutria"}
	inputs := make([]string, len(files))
	for i, name := range files {
		src, err := os.ReadFile(filepath.Join(benchmarkFixtureDir, "sales_report", name))
		if err != nil {
			b.Fatal(err)
		}
		inputs[i] = string(src)
	}
	b.ReportAllocs()
	b.ResetTimer()
	functions := 0
	for i := 0; i < b.N; i++ {
		functions = 0
		for j, name := range files {
			p, err := Parse(name, inputs[j])
			if err != nil {
				b.Fatal(err)
			}
			functions += len(p.Functions)
		}
	}
	b.StopTimer()
	if functions != 3 {
		b.Fatalf("got %d parsed functions, want 3", functions)
	}
}

func benchRunner(b *testing.B, program string) func(...any) any {
	b.Helper()
	run, _ := benchRunnerWithMachine(b, program)
	return run
}

func benchRunnerWithMachine(b *testing.B, program string) (func(...any) any, *machine) {
	b.Helper()
	root := b.TempDir()
	path := filepath.Join(root, "main.nutria")
	if err := os.WriteFile(path, []byte(program), 0600); err != nil {
		b.Fatal(err)
	}
	m := machine{root: root, extension: ".nutria", out: io.Discard, loaded: map[string]*module{}, loading: map[string]bool{}}
	at := token.Pos{File: path, Line: 1, Column: 1}
	fn := m.load(root, at).funcs["Work"]
	if fn == nil {
		b.Fatal("missing Work benchmark function")
	}
	return func(args ...any) any {
		m.steps, m.written = 0, 0
		return m.call(fn, at, args)
	}, &m
}

const loopCallsProgram = `pkg main
fun Double(n) { ret n * 2 }
fun Work() {
  let total = 0
  for i := 1..1000 { total = total + Double(i) }
  ret total
}
`

const fractalProgram = `pkg main
import io/text
fun Main() {
    let size = %d
    for row := 0..(size - 1) {
        Print(text.Repeat(" ", size - 1 - row))
        for col := 0..row {
            if row & col == col { Print("# ") } else { Print("  ") }
        }
        Println()
    }
}
`

func benchEvalLoopCalls(b *testing.B) {
	run := benchRunner(b, loopCallsProgram)
	const want = int64(1001000)
	if got := run(); got != want {
		b.Fatalf("got %v, want %d", got, want)
	}
	b.ReportAllocs()
	b.ResetTimer()
	var got any
	for i := 0; i < b.N; i++ {
		got = run()
	}
	b.StopTimer()
	if got != want {
		b.Fatalf("got %v, want %d", got, want)
	}
}

func benchEvalFractal(b *testing.B) {
	const size = 128
	// Warm interpretation: no startup, source loading or filesystem I/O
	// in the measured loop, and a fresh in-memory output buffer each draw.
	program := fmt.Sprintf(fractalProgram, size)
	path := filepath.Join(b.TempDir(), "main.nutria")
	if err := os.WriteFile(path, []byte(program), 0600); err != nil {
		b.Fatal(err)
	}
	var before bytes.Buffer
	var m machine
	entry := m.prepare(path, &before, false)
	run := func(out *bytes.Buffer) {
		m.steps, m.written = 0, 0
		m.out = out
		m.call(entry, entry.decl.Name.At, nil)
	}
	run(&before)
	if before.Len() != 24768 || bytes.Count(before.Bytes(), []byte("#")) != 2187 {
		b.Fatalf("wrong fractal size (%d bytes)", before.Len())
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		var out bytes.Buffer
		run(&out)
	}
}

func benchEvalWordCount(b *testing.B) {
	run := benchRunner(b, `pkg main
import collections/dict
fun Work(words) {
  let counts = {}
  for word := words { counts[word] = dict.Get(counts, word, 0) + 1 }
  ret counts
}
`)
	words := &list{boxed: make([]any, 1001)}
	for i := range words.boxed {
		words.boxed[i] = fmt.Sprintf("%c%c%c", 'a'+i/676, 'a'+i/26%26, 'a'+i%26)
	}
	verify := func(got any) {
		b.Helper()
		d, ok := got.(*ordered)
		if !ok || len(d.keys) != len(words.boxed) {
			b.Fatal("word count returned the wrong number of items")
		}
		for i, word := range words.boxed {
			if d.keys[i] != word || d.items[word] != int64(1) {
				b.Fatalf("wrong count or order for %q", word)
			}
		}
	}
	verify(run(words))
	b.ReportAllocs()
	b.ResetTimer()
	var got any
	for i := 0; i < b.N; i++ {
		got = run(words)
	}
	b.StopTimer()
	verify(got)
}

func benchEvalRankRows(b *testing.B) {
	run := benchRunner(b, `pkg main
import collections/list
fun Work(rows) { ret list.Sorted(rows, Before) }
fun Before(a, b) {
  if a["count"] != b["count"] { ret a["count"] > b["count"] }
  ret a["word"] < b["word"]
}
`)
	const size = 1024
	type fixtureRow struct {
		count int64
		word  string
	}
	rows := &list{boxed: make([]any, size)}
	want := make([]fixtureRow, size)
	for i := range rows.boxed {
		n := (i * 541) % size
		r := fixtureRow{count: int64(n%23 + 1), word: fmt.Sprintf("word-%04d", n)}
		want[i] = r
		item := newOrdered(false)
		item.put("word", r.word)
		item.put("count", r.count)
		rows.boxed[i] = item
	}
	sort.Slice(want, func(i, j int) bool {
		if want[i].count != want[j].count {
			return want[i].count > want[j].count
		}
		return want[i].word < want[j].word
	})
	verify := func(got any) {
		b.Helper()
		ranked, ok := got.(*list)
		if !ok || ranked == rows || len(ranked.boxed) != size {
			b.Fatal("ranking did not return a separate list of the expected length")
		}
		for i, item := range ranked.boxed {
			r, ok := item.(*ordered)
			if !ok || r.items["count"] != want[i].count || r.items["word"] != want[i].word {
				b.Fatalf("wrong ranked row at position %d", i)
			}
		}
		for i, item := range rows.boxed {
			if item.(*ordered).items["word"] != fmt.Sprintf("word-%04d", (i*541)%size) {
				b.Fatal("sorting reordered the input list")
			}
		}
	}
	verify(run(rows))
	b.ReportAllocs()
	b.ResetTimer()
	var got any
	for i := 0; i < b.N; i++ {
		got = run(rows)
	}
	b.StopTimer()
	verify(got)
}

func benchRunSalesReport(b *testing.B) {
	original := filepath.Join(benchmarkFixtureDir, "sales_report")
	root := b.TempDir()
	// Copy exactly the expected files before timing. A developer's local
	// settings JSON or extra source file must not change the workload.
	for _, name := range []string{"main.nutria", "summary.nutria", "report/total.nutria", "orders.json"} {
		data, err := os.ReadFile(filepath.Join(original, name))
		if err != nil {
			b.Fatal(err)
		}
		dst := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(dst), 0700); err != nil {
			b.Fatal(err)
		}
		if err := os.WriteFile(dst, data, 0600); err != nil {
			b.Fatal(err)
		}
	}
	entry := filepath.Join(root, "main.nutria")
	var out bytes.Buffer
	run := func() {
		out.Reset()
		if err := Run(entry, &out); err != nil {
			b.Fatal(err)
		}
	}
	run()
	if out.String() != saleOutput {
		b.Fatalf("unexpected report: %q", out.String())
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		run()
	}
	b.StopTimer()
	if out.String() != saleOutput {
		b.Fatalf("unexpected report: %q", out.String())
	}
}

func benchCLIHello(b *testing.B) {
	binary := os.Getenv("NUTRIA_BENCH_BIN")
	if binary == "" {
		b.Skip("use scripts/bench.sh to supply the CLI binary")
	}
	entry, err := filepath.Abs(filepath.Join(benchmarkFixtureDir, "hello", "main.nutria"))
	if err != nil {
		b.Fatal(err)
	}
	cwd := b.TempDir()
	run := func() []byte {
		cmd := exec.Command(binary, entry)
		cmd.Dir = cwd
		out, err := cmd.Output()
		if err != nil {
			b.Fatal(err)
		}
		return out
	}
	const want = "Hello, Nutria!\n"
	if got := string(run()); got != want {
		b.Fatalf("unexpected CLI output: %q", got)
	}
	// The Go test's allocation counters cannot measure allocations in the
	// child process. Report wall time only for this workload.
	b.ResetTimer()
	var got []byte
	for i := 0; i < b.N; i++ {
		got = run()
	}
	b.StopTimer()
	if string(got) != want {
		b.Fatalf("unexpected CLI output: %q", got)
	}
}
