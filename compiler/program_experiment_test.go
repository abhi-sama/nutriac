//go:build nutria_experimental_prepared_program && !js && !wasip1

package compiler

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"github.com/nutria-lang/nutriac/token"
)

const programHostSource = `pkg main
import host/catalog
import os/cli
fun Identity(x: catalog.Box) catalog.Box { return x }
fun Main() {
    let input = catalog.Box { items: [catalog.Item { labels: [cli.Args()[0]] }] }
    match catalog.Read(input) {
        ok(box) {
            let typed = Identity(box)
            Println(typed.items[0].labels[0])
            let labels = typed.items[0].labels
            labels[0] = "guest edit"
        }
        err(code, _) -> Println(code)
    }
    let read = catalog.Read
    match read(input) {
        ok(box) -> Println(box.items[0].labels[0])
        err(code, _) -> Println(code)
    }
}`

const programHostKey = "host/catalog.Read"

type programTestContextKey struct{}

func programSchema() []ProgramHostModule {
	return []ProgramHostModule{{
		Path: "host/catalog",
		Records: []HostRecord{
			{Name: "Item", Fields: []HostField{{Name: "labels", Type: "List<String>"}}},
			{Name: "Box", Fields: []HostField{{Name: "items", Type: "List<Item>"}}},
		},
		Functions: []ProgramHostFunction{{Name: "Read", Params: []string{"Box"}, Result: "Box", Effects: []string{"catalog.read"}}},
	}}
}

func programHostOptions(t testing.TB, mark string, allow bool, calls, grants *atomic.Int64) ProgramRunOptions {
	t.Helper()
	payload := map[string]any{"items": []any{map[string]any{"labels": []any{mark}}}}
	label := func(x any) []any { return x.(map[string]any)["items"].([]any)[0].(map[string]any)["labels"].([]any) }
	call := func(ctx context.Context, args []any) HostResult {
		calls.Add(1)
		if ctx.Value(programTestContextKey{}) != mark || label(args[0])[0] != mark || label(payload)[0] != mark {
			t.Errorf("callback crossed run: %v %v %v", ctx.Value(programTestContextKey{}), args, payload)
		}
		label(args[0])[0] = "callback edit"
		return HostResult{Value: payload}
	}
	grant := func(ctx context.Context, args []any) bool {
		grants.Add(1)
		if ctx.Value(programTestContextKey{}) != mark || label(args[0])[0] != mark {
			t.Errorf("grant crossed run: %v %v", ctx.Value(programTestContextKey{}), args)
		}
		label(args[0])[0] = "grant edit"
		return allow
	}
	return ProgramRunOptions{Args: []string{mark}, HostBindings: map[string]HostCallback{programHostKey: call}, HostGrants: map[string]HostGrant{programHostKey: grant}, HostCallLimit: 2}
}
func programLegacyOptions(src string, schema []ProgramHostModule, o ProgramRunOptions) EmbeddedOptions {
	registry := make([]HostModule, len(schema))
	for i, spec := range schema {
		registry[i] = HostModule{Path: spec.Path, Records: spec.Records}
		for _, f := range spec.Functions {
			registry[i].Functions = append(registry[i].Functions, HostFunction{Name: f.Name, Params: f.Params, Result: f.Result, Effects: f.Effects, Call: o.HostBindings[spec.Path+"."+f.Name]})
		}
	}
	return EmbeddedOptions{Source: src, Args: o.Args, Stdout: o.Stdout, ReadFS: o.ReadFS, CreateFS: o.CreateFS, HTTPSHosts: o.HTTPSHosts, Clock: o.Clock, HostModules: registry, HostGrants: o.HostGrants, HostCallLimit: o.HostCallLimit}
}
func programEqualError(t testing.TB, got, want error) {
	t.Helper()
	var a, b *token.Diagnostic
	if errors.As(got, &a) && errors.As(want, &b) {
		if !reflect.DeepEqual(a, b) {
			t.Fatalf("diagnostic mismatch: %#v != %#v", a, b)
		}
		return
	}
	if !errors.Is(got, want) {
		t.Fatalf("error mismatch: %v != %v", got, want)
	}
}

func TestProgramHostAuthority(t *testing.T) {
	ctx := context.Background()
	schema := programSchema()
	p, err := CompileProgram(ctx, CompileOptions{Source: programHostSource, HostModules: schema})
	if err != nil {
		t.Fatal(err)
	}
	// Caller-owned declaration slices are snapshots, not live registrations.
	schema[0].Records[0].Fields[0].Type = "List<Int>"
	schema[0].Functions[0].Params[0] = "Int"
	schema[0].Functions[0].Effects[0] = "catalog.write"
	for _, slot := range p.slots {
		if slot.signature.call != nil || slot.signature.grant != nil {
			t.Fatal("compiled authority")
		}
	}
	var a, b, c, d, e, f atomic.Int64
	run := func(mark string, allow bool, calls, grants *atomic.Int64, n int) {
		opts := programHostOptions(t, mark, allow, calls, grants)
		var out bytes.Buffer
		opts.Stdout = &out
		got, err := p.Run(context.WithValue(ctx, programTestContextKey{}, mark), opts)
		if allow {
			if err != nil || out.String() != mark+"\n"+mark+"\n" || got.Value != nil || got.Stats.Steps != 95 || got.Stats.HostCalls != 2 || got.Stats.WrittenBytes != out.Len() || calls.Load() != int64(n*2) || grants.Load() != int64(n*2) {
				t.Errorf("allowed %s: %v %+v %q calls %d grants %d", mark, err, got, out.String(), calls.Load(), grants.Load())
			}
		} else {
			var d *token.Diagnostic
			if !errors.As(err, &d) || d.Code != token.EmbeddedDenied || out.Len() != 0 || got.Stats.HostCalls != 1 || got.Stats.Steps == 0 || calls.Load() != 0 || grants.Load() != int64(n) {
				t.Errorf("denied %s: %v %+v %q %d %d", mark, err, got, out.String(), calls.Load(), grants.Load())
			}
		}
	}
	run("A", true, &a, &b, 1)
	run("B", false, &c, &d, 1)
	run("C", true, &e, &f, 1)
	var wg sync.WaitGroup
	for _, tc := range []struct {
		mark          string
		calls, grants *atomic.Int64
	}{{"A", &a, &b}, {"C", &e, &f}} {
		tc := tc
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 2; i <= 21; i++ {
				run(tc.mark, true, tc.calls, tc.grants, i)
			}
		}()
	}
	wg.Wait()
	// Guaranteed overlapping host callbacks, not just runnable goroutines.
	ready := make(chan string, 2)
	leave := make(chan struct{})
	for _, mark := range []string{"A", "C"} {
		mark := mark
		wg.Add(1)
		go func() {
			defer wg.Done()
			var c, g atomic.Int64
			o := programHostOptions(t, mark, true, &c, &g)
			call := o.HostBindings[programHostKey]
			first := true
			o.HostBindings[programHostKey] = func(ctx context.Context, a []any) HostResult {
				if first {
					first = false
					ready <- mark
					<-leave
				}
				return call(ctx, a)
			}
			var out bytes.Buffer
			o.Stdout = &out
			got, err := p.Run(context.WithValue(ctx, programTestContextKey{}, mark), o)
			if err != nil || out.String() != mark+"\n"+mark+"\n" || got.Stats.HostCalls != 2 {
				t.Errorf("overlap %v %q %+v", err, out.String(), got)
			}
		}()
	}
	timer := time.NewTimer(30 * time.Second)
	defer timer.Stop()
	for i := 0; i < 2; i++ {
		select {
		case <-ready:
		case <-timer.C:
			close(leave)
			wg.Wait()
			t.Fatal("callbacks did not overlap")
		}
	}
	close(leave)
	wg.Wait()
	// Unknown keys are setup errors; missing known callback/grant is
	// denied at call, before either provider or predicate can run.
	for _, alter := range []func(*ProgramRunOptions){
		func(o *ProgramRunOptions) { o.HostBindings = nil },
		func(o *ProgramRunOptions) { o.HostGrants = nil },
		func(o *ProgramRunOptions) { o.HostBindings[programHostKey] = nil },
		func(o *ProgramRunOptions) { o.HostGrants[programHostKey] = nil },
		func(o *ProgramRunOptions) { o.HostBindings["host/catalog.Other"] = nil },
		func(o *ProgramRunOptions) { o.HostGrants["host/catalog.Other"] = nil },
	} {
		var c, g atomic.Int64
		o := programHostOptions(t, "missing", true, &c, &g)
		alter(&o)
		got, err := p.Run(ctx, o)
		if err == nil || got.Stats.HostCalls != 0 || c.Load() != 0 || g.Load() != 0 {
			t.Fatalf("invalid binding: %v %+v %d %d", err, got, c.Load(), g.Load())
		}
	}
	// Wrong nested provider shape fails at actual result conversion.
	var c2, g2 atomic.Int64
	bad := programHostOptions(t, "bad", true, &c2, &g2)
	bad.HostBindings[programHostKey] = func(context.Context, []any) HostResult {
		return HostResult{Value: map[string]any{"items": []any{map[string]any{"labels": []any{int64(1)}}}}}
	}
	got, err := p.Run(context.WithValue(ctx, programTestContextKey{}, "bad"), bad)
	if err == nil || !strings.Contains(err.Error(), "incompatible or oversized host result") || got.Stats.HostCalls != 1 || got.Value != nil {
		t.Fatal(err, got)
	}
	// Type declaration fails at compile, before any live provider exists.
	invalid := programSchema()
	invalid[0].Records[0].Fields[0].Type = "List<Unknown>"
	if _, err := CompileProgram(ctx, CompileOptions{Source: programHostSource, HostModules: invalid}); err == nil {
		t.Fatal("bad nested schema compiled")
	}
	untaken := `pkg main
import host/catalog
fun Main() { if false { let _ = catalog.Read(catalog.Box{items:[]}) }; Println("safe") }
`
	p, err = CompileProgram(ctx, CompileOptions{Source: untaken, HostModules: programSchema()})
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	got, err = p.Run(ctx, ProgramRunOptions{Stdout: &out})
	if err != nil || out.String() != "safe\n" || got.Stats.HostCalls != 0 {
		t.Fatal(err, out.String(), got)
	}
}

func TestProgramHostParityAndCancellation(t *testing.T) {
	ctx := context.Background()
	for _, source := range []string{programHostSource, strings.Replace(programHostSource, "let read = catalog.Read", "let read = fun(x) { return catalog.Read(x) }", 1)} {
		p, err := CompileProgram(ctx, CompileOptions{Source: source, HostModules: programSchema()})
		if err != nil {
			t.Fatal(err)
		}
		for _, tc := range []struct {
			mark  string
			limit int
			allow bool
		}{{"allowed", 2, true}, {"denied", 2, false}, {"quota", 1, true}, {"quota again", 1, true}, {"allowed again", 2, true}} {
			var c, g, fc, fg atomic.Int64
			a, b := programHostOptions(t, tc.mark, tc.allow, &c, &g), programHostOptions(t, tc.mark, tc.allow, &fc, &fg)
			a.HostCallLimit, b.HostCallLimit = tc.limit, tc.limit
			var ao, bo bytes.Buffer
			a.Stdout, b.Stdout = &ao, &bo
			runctx := context.WithValue(ctx, programTestContextKey{}, tc.mark)
			got, err := p.Run(runctx, a)
			want := RunEmbedded(runctx, programLegacyOptions(source, programSchema(), b))
			programEqualError(t, err, want)
			if ao.String() != bo.String() || c.Load() != fc.Load() || g.Load() != fg.Load() || got.Stats.HostCalls != int(g.Load()) {
				t.Fatal(err, got, ao.String(), bo.String(), c.Load(), g.Load())
			}
		}
		// Cancellation between current grant and callback must not invoke
		// the callback, and it cannot cancel a later independent run.
		cancelCtx, cancel := context.WithCancel(ctx)
		var c, g atomic.Int64
		o := programHostOptions(t, "cancel", true, &c, &g)
		o.HostGrants[programHostKey] = func(context.Context, []any) bool { cancel(); return true }
		got, err := p.Run(cancelCtx, o)
		if !errors.Is(err, context.Canceled) || c.Load() != 0 || got.Stats.HostCalls != 1 {
			t.Fatal(err, got, c.Load())
		}
		if got, err = p.Run(cancelCtx, o); !errors.Is(err, context.Canceled) || got.Stats != (ProgramStats{}) {
			t.Fatal(err, got)
		}
		o = programHostOptions(t, "fresh", true, &c, &g)
		if got, err = p.Run(context.WithValue(ctx, programTestContextKey{}, "fresh"), o); err != nil || got.Stats.HostCalls != 2 || c.Load() != 2 {
			t.Fatal(err, got)
		}
	}
	cancelCtx, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := CompileProgram(cancelCtx, CompileOptions{Source: programHostSource}); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestProgramCheckedAndExactMainParity(t *testing.T) {
	ctx := context.Background()
	for _, src := range []string{
		"pkg main\nfun Main( {",
		"pkg wrong\nfun Main() {}",
		"pkg main\nfun Other() {}",
		"pkg main\nfun Main(x) {}",
		"pkg main\nfun Main() Int { return 1 }",
		"pkg main\nimport foreign/nope\nfun Main() {}",
		"pkg main\nimport enc/json\nfun Main() { let _ = json.Loads(42) }",
		"pkg main\nfun Broken(x: Int) Int { return x }; fun Main() { let _ = Broken(false) }",
	} {
		if _, err := CompileProgram(ctx, CompileOptions{Source: src}); err == nil {
			t.Fatalf("checker permitted %s", src)
		}
	}
	for _, src := range []string{
		"pkg main\nfun Main() { Println(42) }",
		"pkg main\nimport io/text\nfun Main() { text.Load(\"x\") }",
		"pkg main\nimport io/text\nfun Main() { let _ = text.TryCreate(\"x\", \"y\") }",
		"pkg main\nimport os/cli\nfun Main() { Println(\"before\"); cli.Fail(\"no\") }",
		"pkg main\nfun Main() { for true {} }",
		"pkg main\nfun Divide(y: Int) Int {return 1/y}\nfun Main() {Println(Divide(0))}",
	} {
		p, err := CompileProgram(ctx, CompileOptions{Source: src})
		if err != nil {
			t.Fatalf("compile %s: %v", src, err)
		}
		var a, b bytes.Buffer
		want := RunEmbedded(ctx, EmbeddedOptions{Source: src, Stdout: &a})
		for i := 0; i < 2; i++ {
			b.Reset()
			got, err := p.Run(ctx, ProgramRunOptions{Stdout: &b})
			programEqualError(t, err, want)
			if got.Value != nil || a.String() != b.String() || got.Stats.WrittenBytes != b.Len() {
				t.Fatal(err, got, a.String(), b.String())
			}
		}
	}
	p, err := CompileProgram(ctx, CompileOptions{Source: "pkg main\nfun Main() { for i := 1..100 { Println(i) } }"})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		var out bytes.Buffer
		got, err := p.Run(ctx, ProgramRunOptions{MaxSteps: 15, Stdout: &out})
		var d *token.Diagnostic
		if !errors.As(err, &d) || d.Code != token.EmbeddedStepLimit || got.Stats.Steps > 15 || got.Stats.Steps == 0 || got.Value != nil {
			t.Fatal(err, got)
		}
	}
	if got, err := p.Run(ctx, ProgramRunOptions{}); err != nil || got.Stats.Steps <= 15 {
		t.Fatal(err, got)
	}
	for _, limit := range []int{-1, MaxRunSteps + 1} {
		if got, err := p.Run(ctx, ProgramRunOptions{MaxSteps: limit}); err == nil || got.Stats != (ProgramStats{}) {
			t.Fatal(err, got)
		}
	}
}

func TestProgramIndependentRuntimeState(t *testing.T) {
	ctx := context.Background()
	source := `pkg main
import (os/cli, io/text, datetime, collections/list, random)
enum Order { Less, Equal }
record Box { data: List }
fun Pick(x: Int) Order { if x == 1 { return Order.Equal }; return Order.Less }
fun Main() {
    let base = cli.Args()[0]
    let nums = [1, 2]
    let box = Box { data: nums }
    let data = box.data
    data[0] = 8
    let f = fun(x) { return base + x }
    let result = list.Map(["a","b"], f)
    match Pick(1) {
        case Order.Less -> Println("wrong")
        case Order.Equal -> Println(result[0], nums[0])
        else -> Println("bad")
    }
    Println(text.Load("file"))
    Println(datetime.Format(datetime.Now()))
    let rng = random.New(123)
    Println(random.IntN(rng,100))
}`
	p, err := CompileProgram(ctx, CompileOptions{Source: source})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 8; i++ {
		i := i
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			t.Parallel()
			var a, b bytes.Buffer
			marker := fmt.Sprint(i)
			o := ProgramRunOptions{Args: []string{marker}, Stdout: &a, ReadFS: fstest.MapFS{"file": {Data: []byte("file-" + marker)}}, Clock: func() time.Time { return time.Unix(int64(i), 0).UTC() }}
			if err := RunEmbedded(ctx, programLegacyOptions(source, nil, o)); err != nil {
				t.Fatal(err)
			}
			o.Stdout = &b
			got, err := p.Run(ctx, o)
			if err != nil || a.String() != b.String() || got.Stats.Steps == 0 {
				t.Fatal(err, got, a.String(), b.String())
			}
			o.ReadFS = nil
			o.Stdout = nil
			got, err = p.Run(ctx, o)
			programEqualError(t, err, RunEmbedded(ctx, programLegacyOptions(source, nil, o)))
			if err == nil || got.Stats.Steps == 0 {
				t.Fatal(err, got)
			}
			o.ReadFS = fstest.MapFS{"file": {Data: []byte("file-" + marker)}}
			o.Clock = nil
			got, err = p.Run(ctx, o)
			programEqualError(t, err, RunEmbedded(ctx, programLegacyOptions(source, nil, o)))
			if err == nil || got.Stats.Steps == 0 {
				t.Fatal(err, got)
			}
		})
	}
}

func TestProgramMatchedMainBilledSteps(t *testing.T) {
	paths, want := matchedEmbeddingPaths(t)
	ctx := context.Background()
	for _, path := range paths {
		t.Run(path.name, func(t *testing.T) {
			p, err := CompileProgram(ctx, CompileOptions{Source: path.source})
			if err != nil {
				t.Fatal(err)
			}
			var a, b, c bytes.Buffer
			m, pkg := smvLink(smvParse(t, path.source), false)
			m.out, m.scriptArgs = &a, path.args
			entry := pkg.funcs["Main"]
			m.call(entry, entry.decl.Name.At, nil)
			if err := RunEmbedded(ctx, EmbeddedOptions{Source: path.source, Args: path.args, Stdout: &b}); err != nil {
				t.Fatal(err)
			}
			for i := 0; i < 3; i++ {
				c.Reset()
				got, err := p.Run(ctx, ProgramRunOptions{Args: path.args, Stdout: &c})
				if err != nil || got.Stats.Steps != m.steps || c.String() != a.String() || c.String() != b.String() {
					t.Fatal(err, got, m.steps, c.String(), a.String())
				}
			}
			matchedOutput(t, path, c.String(), want)
			t.Logf("exact steps %d, stdout %d bytes", m.steps, c.Len())
		})
	}
}

func BenchmarkProgramHostDispatch(b *testing.B) {
	ctx := context.WithValue(context.Background(), programTestContextKey{}, "benchmark")
	var c, g atomic.Int64
	o := programHostOptions(b, "benchmark", true, &c, &g)
	legacy := programLegacyOptions(programHostSource, programSchema(), o)
	for _, mode := range []string{"Fresh", "ColdCompiled", "WarmCompiled"} {
		b.Run(mode, func(b *testing.B) {
			var p *Program
			var err error
			if mode == "WarmCompiled" {
				p, err = CompileProgram(ctx, CompileOptions{Source: programHostSource, HostModules: programSchema()})
				if err != nil {
					b.Fatal(err)
				}
			}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				switch mode {
				case "Fresh":
					err = RunEmbedded(ctx, legacy)
				case "ColdCompiled":
					p, err = CompileProgram(ctx, CompileOptions{Source: programHostSource, HostModules: programSchema()})
					if err == nil {
						_, err = p.Run(ctx, o)
					}
				case "WarmCompiled":
					_, err = p.Run(ctx, o)
				}
				if err != nil {
					b.Fatal(err)
				}
			}
			b.StopTimer()
			b.ReportMetric(2, "host_calls/op")
		})
	}
}

func TestProgramMatchedCurrentMainSteps(t *testing.T) {
	model := strings.Replace(smvRead(t, "machine.nutria"), "import (core/result, enc/json, os/cli)", "import (core/result, enc/json, os/cli, collections/list)", 1)
	wire := smvRead(t, "wire.nutria")
	i := strings.LastIndex(wire, "fun Main() {")
	if i < 0 {
		t.Fatal("wire Main")
	}
	source := model + "\n" + smvRead(t, "compiled-policy-typed.nutria.txt") + "\n" + wire[:i] + smvRead(t, "compiled-policy-main.nutria.txt")
	ctx := context.Background()
	p, err := CompileProgram(ctx, CompileOptions{Source: source, Entrypoints: []string{"Main", "Step", "CheckedStep", "CheckedBatch"}})
	if err != nil {
		t.Fatal(err)
	}
	for _, size := range []int{1, 64} {
		input := smvRead(t, fmt.Sprintf("cost-input-%d.json", size))
		var a, b, c bytes.Buffer
		m, pkg := smvLink(smvParse(t, source), false)
		m.out, m.scriptArgs = &a, []string{input}
		entry := pkg.funcs["Main"]
		m.call(entry, entry.decl.Name.At, nil)
		if err := RunEmbedded(ctx, EmbeddedOptions{Source: source, Args: []string{input}, Stdout: &b}); err != nil {
			t.Fatal(err)
		}
		r, err := p.Run(ctx, ProgramRunOptions{Entry: "Main", Args: []string{input}, Stdout: &c})
		if err != nil || r.Stats.Steps != m.steps || r.Stats.BoundarySteps != 0 || a.String() != b.String() || a.String() != c.String() {
			t.Fatal(err, r, m.steps)
		}
		t.Logf("same current matched source legacy/compiled JSON %d transitions: exactly %d steps, stdout %d bytes", size, m.steps, a.Len())
	}
}

type programCreateCounter struct {
	names    map[string]string
	attempts int
}

func (c *programCreateCounter) CreateFile(_ context.Context, name, contents string) error {
	c.attempts++
	if _, ok := c.names[name]; ok {
		return fs.ErrExist
	}
	c.names[name] = contents
	return nil
}

type programOutputCounter int

func (w *programOutputCounter) Write(b []byte) (int, error) {
	*w += programOutputCounter(len(b))
	return len(b), nil
}
func (w *programOutputCounter) WriteString(s string) (int, error) {
	*w += programOutputCounter(len(s))
	return len(s), nil
}

func TestProgramIndependentHostFileAndOutputBudgets(t *testing.T) {
	ctx := context.Background()
	schema := []ProgramHostModule{{Path: "host/catalog", Functions: []ProgramHostFunction{{Name: "Read", Result: "String", Effects: []string{"catalog.read"}}}}}
	const hostSource = `pkg main
import host/catalog
fun Main() {
    let _ = catalog.Read()
    let _ = catalog.Read()
    Println("two fit")
    let _ = catalog.Read()
}`
	p, err := CompileProgram(ctx, CompileOptions{Source: hostSource, HostModules: schema})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		var calls int
		var out bytes.Buffer
		opts := ProgramRunOptions{Stdout: &out, HostBindings: map[string]HostCallback{programHostKey: func(context.Context, []any) HostResult { calls++; return HostResult{Value: strings.Repeat("x", 32768)} }}, HostGrants: map[string]HostGrant{programHostKey: func(context.Context, []any) bool { return true }}}
		r, err := p.Run(ctx, opts)
		if err == nil || !strings.Contains(err.Error(), "oversized host result") || calls != 3 || r.Stats.HostCalls != 3 || out.String() != "two fit\n" {
			t.Fatal(err, r, calls, out.String())
		}
		opts.Stdout = nil
		opts.HostBindings[programHostKey] = func(context.Context, []any) HostResult { panic("private provider detail") }
		r, err = p.Run(ctx, opts)
		if err == nil || !strings.Contains(err.Error(), "callback panicked") || strings.Contains(err.Error(), "private") || r.Stats.HostCalls != 1 {
			t.Fatal(err, r)
		}
	}
	const fileSource = `pkg main
import io/text
fun Main() { for i:=1..129 { let _ = text.TryCreate("same","test") } }
`
	p, err = CompileProgram(ctx, CompileOptions{Source: fileSource})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		fs := &programCreateCounter{names: map[string]string{}}
		r, err := p.Run(ctx, ProgramRunOptions{CreateFS: fs})
		if err == nil || !strings.Contains(err.Error(), "create attempt limit") || fs.attempts != 128 || len(fs.names) != 1 || r.Value != nil {
			t.Fatal(err, r, fs)
		}
	}
	const outputSource = `pkg main
import io/text
fun Main() { let chunk=text.Repeat("x",1048576); for i:=1..17 { Print(chunk) } }
`
	p, err = CompileProgram(ctx, CompileOptions{Source: outputSource})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		var counter programOutputCounter
		r, err := p.Run(ctx, ProgramRunOptions{Stdout: &counter})
		if err == nil || !strings.Contains(err.Error(), "output size limit") || counter != 16*sourceLimit || r.Stats.WrittenBytes != int(counter) || r.Value != nil {
			t.Fatal(err, r, counter)
		}
	}
}
