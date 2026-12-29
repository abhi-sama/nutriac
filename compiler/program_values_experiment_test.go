//go:build nutria_experimental_prepared_program && !js && !wasip1

package compiler

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/nutria-lang/nutriac/token"
)

func TestProgramNamedEntrypointsAndContracts(t *testing.T) {
	ctx := context.Background()
	const source = `pkg main
fun Private(x: Int) Int { return x + 1 }
fun Step(x: Int) Int { return Private(x) }
fun Bad(x) Int { return 1 }
fun NoReturn(x: Int) { Println(x) }
fun Unsupported(x: Set) Set { return x }
`
	p, err := CompileProgram(ctx, CompileOptions{Source: source, Entrypoints: []string{"Step"}})
	if err != nil {
		t.Fatal(err)
	}
	got, err := p.Run(ctx, ProgramRunOptions{Entry: "Step", Inputs: []any{int64(41)}})
	if err != nil || got.Value != int64(42) || got.Stats.InputNodes != 1 || got.Stats.OutputNodes != 1 || got.Stats.BoundarySteps != 2 || got.Stats.GuestSteps+got.Stats.BoundarySteps != got.Stats.Steps {
		t.Fatal(err, got)
	}
	for _, o := range []ProgramRunOptions{
		{Entry: "Private", Inputs: []any{int64(1)}}, {Entry: ""}, {Entry: "Main"}, {Entry: "Step"},
		{Entry: "Step", Inputs: []any{float64(1)}}, {Entry: "Step", Inputs: []any{int(1)}},
		{Entry: "Step", Inputs: []any{int64(1), int64(2)}},
	} {
		got, err = p.Run(ctx, o)
		if err == nil || got.Value != nil || got.Stats.GuestSteps != 0 {
			t.Fatal("invalid invocation executed", o, got, err)
		}
	}
	for _, names := range [][]string{nil, {"Unknown"}, {"Step", "Step"}, {"Bad"}, {"NoReturn"}, {"Unsupported"}, {"Main"}} {
		if _, err := CompileProgram(ctx, CompileOptions{Source: source, Entrypoints: names}); err == nil {
			t.Fatal("invalid entry allowed", names)
		}
	}
	mixed := source + "\nfun Main() { Println(Step(41)) }"
	p, err = CompileProgram(ctx, CompileOptions{Source: mixed, Entrypoints: []string{"Step", "Main"}})
	if err != nil {
		t.Fatal(err)
	}
	got, err = p.Run(ctx, ProgramRunOptions{})
	if err != nil || got.Value != nil || got.Stats.WrittenBytes != 3 || got.Stats.BoundarySteps != 0 {
		t.Fatal(err, got)
	}
	if got, err = p.Run(ctx, ProgramRunOptions{Inputs: []any{int64(1)}}); err == nil || got.Stats.GuestSteps != 0 {
		t.Fatal("Main accepted typed inputs", got, err)
	}
}

func TestProgramDetachedValuesAndAliases(t *testing.T) {
	ctx := context.Background()
	const source = `pkg main
import core/result
enum Order { Less, Equal }
record Box { data: List, order: Order }
record Other { data: List, order: Order }
fun Step(x: Box) Result {
    let alias = x.data
    alias[0] = 9
    return result.Success((x, x.order, true, null, {"b": 2, true: 3, 8: 4}))
}
fun Failure(x: String) Result { return result.Failure("bad_input", x) }
fun Null() Result { return result.Success(null) }
fun Lists(x: List, y: List) Int { x[0] = 8; return y[0] }
fun EchoTuple(x: Tuple) Tuple { return x }
fun Hostility(x: Int) Int { return x }
`
	p, err := CompileProgram(ctx, CompileOptions{Source: source, Entrypoints: []string{"Step", "Failure", "Null", "Lists", "EchoTuple", "Hostility"}})
	if err != nil {
		t.Fatal(err)
	}
	values := []any{int64(1), float64(2.0)}
	input := ProgramRecord{Type: "main.Box", Fields: map[string]any{"data": values, "order": ProgramEnum{"main.Order", "Equal"}}}
	run := func() (ProgramRecord, ProgramStats) {
		got, err := p.Run(ctx, ProgramRunOptions{Entry: "Step", Inputs: []any{input}})
		if err != nil {
			t.Fatal(err)
		}
		r := got.Value.(ProgramResultValue)
		if !r.OK || r.Code != "" || r.Message != "" {
			t.Fatal(r)
		}
		items := r.Value.(ProgramTuple).Items
		box := items[0].(ProgramRecord)
		if box.Type != "main.Box" || items[1] != (ProgramEnum{"main.Order", "Equal"}) || items[2] != true || items[3] != nil || !reflect.DeepEqual(items[4], ProgramDict{Entries: []ProgramDictEntry{{"b", int64(2)}, {true, int64(3)}, {int64(8), int64(4)}}}) {
			t.Fatal(items)
		}
		if box.Fields["data"].([]any)[0] != int64(9) || values[0] != int64(1) {
			t.Fatal("guest alias or detached input violated", box, values)
		}
		return box, got.Stats
	}
	box, stats := run()
	box.Fields["data"].([]any)[0] = int64(99)
	box.Fields["order"] = nil
	b2, stats2 := run()
	if b2.Fields["data"].([]any)[0] != int64(9) || stats != stats2 {
		t.Fatal("return mutated subsequent run", b2, stats, stats2)
	}
	// The same immutable input tree can be used concurrently; caller-owned
	// container mutation during conversion is outside the Go API contract.
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			got, err := p.Run(ctx, ProgramRunOptions{Entry: "Step", Inputs: []any{input}})
			if err != nil || !reflect.DeepEqual(got.Stats, stats) {
				t.Errorf("concurrent value run %v %+v", err, got)
			}
		}()
	}
	wg.Wait()
	got, err := p.Run(ctx, ProgramRunOptions{Entry: "Lists", Inputs: []any{values, values}})
	if err != nil || got.Value != int64(1) || values[0] != int64(1) {
		t.Fatal("host aliases must be expanded", err, got, values)
	}
	got, err = p.Run(ctx, ProgramRunOptions{Entry: "Failure", Inputs: []any{"detail"}})
	if err != nil || got.Value != (ProgramResultValue{Code: "bad_input", Message: "detail"}) {
		t.Fatal(err, got)
	}
	got, err = p.Run(ctx, ProgramRunOptions{Entry: "Null"})
	if err != nil || got.Value != (ProgramResultValue{OK: true, Value: nil}) {
		t.Fatal(err, got)
	}
	tuple := ProgramTuple{Items: []any{ProgramResultValue{OK: true, Value: ProgramDict{Entries: []ProgramDictEntry{{"key", []any{int64(7), false, nil}}}}}, ProgramResultValue{Code: "missing", Message: "not found"}}}
	got, err = p.Run(ctx, ProgramRunOptions{Entry: "EchoTuple", Inputs: []any{tuple}})
	if err != nil || !reflect.DeepEqual(got.Value, tuple) {
		t.Fatal(err, got)
	}
	for _, bad := range []any{
		ProgramRecord{Type: "main.Other", Fields: input.Fields},
		ProgramRecord{Type: "main.Box", Fields: map[string]any{"data": values}},
		ProgramRecord{Type: "main.Box", Fields: map[string]any{"data": values, "extra": nil}},
		ProgramRecord{Type: "main.Box", Fields: map[string]any{"data": int64(1), "order": ProgramEnum{"main.Order", "Equal"}}},
		ProgramRecord{Type: "main.Box", Fields: map[string]any{"data": values, "order": ProgramEnum{"main.Order", "Missing"}}},
	} {
		got, err = p.Run(ctx, ProgramRunOptions{Entry: "Step", Inputs: []any{bad}})
		if err == nil || got.Value != nil || got.Stats.GuestSteps != 0 {
			t.Fatal("bad input executed", bad, got, err)
		}
	}
	for _, bad := range []any{
		ProgramTuple{},
		ProgramTuple{Items: []any{int64(1)}},
		ProgramResultValue{OK: true, Code: "contradiction"},
		ProgramResultValue{Code: "bad", Value: int64(1)},
		ProgramResultValue{Code: "INVALID"},
		ProgramDict{Entries: []ProgramDictEntry{{"a", int64(1)}, {"a", int64(2)}}},
		ProgramDict{Entries: []ProgramDictEntry{{float64(1), int64(2)}}},
		math.NaN(), math.Inf(1), uint64(1), func() {}, map[string]any{"untyped": true}, &values, "\xff",
	} {
		got, err = p.Run(ctx, ProgramRunOptions{Entry: "EchoTuple", Inputs: []any{ProgramTuple{Items: []any{bad, nil}}}})
		if err == nil || got.Value != nil || got.Stats.GuestSteps != 0 {
			t.Fatal("malformed arbitrary value executed", got, err)
		}
	}
}

func TestProgramBoundaryLimits(t *testing.T) {
	ctx := context.Background()
	const source = `pkg main
import random
fun Echo(x: List) List {return x}
fun EchoString(x: String) String {return x}
fun EchoTuple(x: Tuple) Tuple {return x}
fun Cycle() List { let xs=[null]; xs[0]=xs; return xs }
fun Unsupported() List { return [random.New(0)] }
fun TooDeep() List { let xs=[]; for i:=1..33 { xs=[xs] }; return xs }
`
	p, err := CompileProgram(ctx, CompileOptions{Source: source, Entrypoints: []string{"Echo", "EchoString", "EchoTuple", "Cycle", "Unsupported", "TooDeep"}})
	if err != nil {
		t.Fatal(err)
	}
	// One list node per crossing, plus one per element. Test combined
	// below/at/above limits, and the input-only limit before guest work.
	for _, n := range []int{ProgramValueMaxNodes/2 - 2, ProgramValueMaxNodes/2 - 1, ProgramValueMaxNodes / 2, ProgramValueMaxNodes} {
		got, err := p.Run(ctx, ProgramRunOptions{Entry: "Echo", Inputs: []any{make([]any, n)}})
		wantOK := 2*(n+1) <= ProgramValueMaxNodes
		if (err == nil) != wantOK {
			t.Fatal("node limit", n, got.Stats, err)
		}
		if wantOK {
			if got.Stats.InputNodes != n+1 || got.Stats.OutputNodes != n+1 || got.Stats.BoundarySteps != 2*(n+1) || len(got.Value.([]any)) != n {
				t.Fatal(got.Stats)
			}
		} else {
			if got.Value != nil || got.Stats.InputNodes+got.Stats.OutputNodes > ProgramValueMaxNodes {
				t.Fatal(got)
			}
			if n == ProgramValueMaxNodes && got.Stats.GuestSteps != 0 {
				t.Fatal("oversize input executed", got.Stats)
			}
			if n == ProgramValueMaxNodes/2 && got.Stats.GuestSteps == 0 {
				t.Fatal("expected output rejection", got.Stats)
			}
		}
	}
	for _, n := range []int{ProgramValueMaxBytes/2 - 1, ProgramValueMaxBytes / 2, ProgramValueMaxBytes/2 + 1, ProgramValueMaxBytes + 1} {
		got, err := p.Run(ctx, ProgramRunOptions{Entry: "EchoString", Inputs: []any{strings.Repeat("a", n)}})
		wantOK := 2*n <= ProgramValueMaxBytes
		if (err == nil) != wantOK {
			t.Fatal("byte limit", n, got.Stats, err)
		}
		if wantOK && (got.Stats.InputBytes != n || got.Stats.OutputBytes != n || len(got.Value.(string)) != n) {
			t.Fatal(got.Stats)
		}
		if !wantOK && (got.Value != nil || got.Stats.InputBytes+got.Stats.OutputBytes > ProgramValueMaxBytes) {
			t.Fatal(got.Stats)
		}
	}
	// Alternate Tuple and Result containers. Exactly 32 levels including
	// the scalar leaf pass; the 33rd fails before guest code.
	for _, levels := range []int{ProgramValueMaxDepth - 1, ProgramValueMaxDepth, ProgramValueMaxDepth + 1} {
		var input any = int64(1)
		for i := 0; i < levels-1; i++ {
			if i == levels-2 || i%2 == 0 {
				input = ProgramTuple{Items: []any{input, nil}}
			} else {
				input = ProgramResultValue{OK: true, Value: input}
			}
		}
		got, err := p.Run(ctx, ProgramRunOptions{Entry: "EchoTuple", Inputs: []any{input}})
		if (err == nil) != (levels <= ProgramValueMaxDepth) {
			t.Fatal("depth", levels, got.Stats, err)
		}
		if err != nil && (got.Value != nil || got.Stats.GuestSteps != 0) {
			t.Fatal(got)
		}
	}
	cyclic := make([]any, 1)
	cyclic[0] = ProgramResultValue{OK: true, Value: cyclic}
	got, err := p.Run(ctx, ProgramRunOptions{Entry: "EchoTuple", Inputs: []any{ProgramTuple{Items: []any{cyclic, nil}}}})
	if err == nil || !strings.Contains(err.Error(), "cyclic Go input") || got.Value != nil || got.Stats.GuestSteps != 0 {
		t.Fatal(err, got)
	}
	for _, entry := range []string{"Cycle", "Unsupported", "TooDeep"} {
		got, err = p.Run(ctx, ProgramRunOptions{Entry: entry})
		if err == nil || got.Value != nil || got.Stats.GuestSteps == 0 || got.Stats.OutputNodes == 0 {
			t.Fatal("bad output", entry, err, got)
		}
	}
	// Fail during output metering with actual guest work, no partial value.
	good, err := p.Run(ctx, ProgramRunOptions{Entry: "EchoString", Inputs: []any{"hello"}})
	if err != nil {
		t.Fatal(err)
	}
	got, err = p.Run(ctx, ProgramRunOptions{Entry: "EchoString", Inputs: []any{"hello"}, MaxSteps: good.Stats.Steps - 1})
	var d *token.Diagnostic
	if !errors.As(err, &d) || d.Code != token.EmbeddedStepLimit || got.Value != nil || got.Stats.GuestSteps != good.Stats.GuestSteps || got.Stats.Steps >= good.Stats.Steps {
		t.Fatal(err, got, good)
	}
	got, err = p.Run(ctx, ProgramRunOptions{Entry: "EchoString", Inputs: []any{"hello"}, MaxSteps: good.Stats.Steps})
	if err != nil || got.Value != "hello" || got.Stats != good.Stats {
		t.Fatal(err, got, good)
	}
}

func TestProgramTypedHostAndDescriptor(t *testing.T) {
	ctx := context.Background()
	const source = `pkg main
import host/catalog
fun Helper(x: catalog.Box) Result { return catalog.Read(x) }
fun Fetch(x: catalog.Box) Result { return Helper(x) }
fun Pure(x: Int) Int { return x + 1 }
`
	opts := CompileOptions{Source: source, Entrypoints: []string{"Fetch", "Pure"}, HostModules: programSchema(), AllowedEffects: []string{"catalog.read"}}
	p, err := CompileProgram(ctx, opts)
	if err != nil {
		t.Fatal(err)
	}
	d := p.Descriptor()
	d2 := p.Descriptor()
	sum := sha256.Sum256([]byte(source))
	if d.SourceSHA256 != hex.EncodeToString(sum[:]) || len(d.ProgramSHA256) != 64 || d.SchemaVersion != 1 || d.Build.GoVersion == "" || len(d.Entrypoints) != 2 || d.Entrypoints[0].Name != "Fetch" || d.Entrypoints[0].Parameters[0].Type != "host/catalog.Box" || !reflect.DeepEqual(d.Entrypoints[0].Effects.Effects, []string{"catalog.read"}) || d.Entrypoints[0].Effects.Unknown {
		t.Fatalf("descriptor %+v", d)
	}
	if !reflect.DeepEqual(d, d2) {
		t.Fatal("descriptor nondeterministic")
	}
	d.Entrypoints[0].Parameters[0].Type = "incorrect"
	d.Entrypoints[0].Effects.Effects[0] = "incorrect"
	d.Records[0].Fields[0].Type = "incorrect"
	d.HostModules[0].Records[0].Fields[0].Type = "incorrect"
	d.HostModules[0].Functions[0].Params[0] = "incorrect"
	d.HostModules[0].Functions[0].Effects[0] = "incorrect"
	d.Build.Features[0] = "incorrect"
	d.AllowedEffects[0] = "incorrect"
	if !reflect.DeepEqual(p.Descriptor(), d2) {
		t.Fatal("descriptor aliased compiled metadata")
	}
	// Ordering an explicit set of entry names differently is deterministic.
	opts.Entrypoints = []string{"Pure", "Fetch"}
	q, err := CompileProgram(ctx, opts)
	if err != nil || !reflect.DeepEqual(q.Descriptor(), d2) {
		t.Fatal("descriptor order", err)
	}
	opts.Entrypoints = []string{"Pure"}
	q, err = CompileProgram(ctx, opts)
	if err != nil || q.Descriptor().ProgramSHA256 == d2.ProgramSHA256 {
		t.Fatal("entrypoint set not digested", err)
	}
	opts.Entrypoints = []string{"Fetch", "Pure"}
	opts.AllowedEffects = []string{}
	if _, err = CompileProgram(ctx, opts); err == nil || !strings.Contains(err.Error(), "catalog.read") {
		t.Fatal("host effect restriction bypassed", err)
	}
	opts.AllowedEffects = []string{"catalog.read", "unknown"}
	if _, err = CompileProgram(ctx, opts); err == nil {
		t.Fatal("unknown declared allowlist effect accepted")
	}

	mark := "typed"
	var calls, grants atomic.Int64
	o := programHostOptions(t, mark, true, &calls, &grants)
	o.Entry = "Fetch"
	o.Inputs = []any{ProgramRecord{Type: "host/catalog.Box", Fields: map[string]any{"items": []any{ProgramRecord{Type: "host/catalog.Item", Fields: map[string]any{"labels": []any{mark}}}}}}}
	got, err := p.Run(context.WithValue(ctx, programTestContextKey{}, mark), o)
	if err != nil || got.Stats.HostCalls != 1 || !reflect.DeepEqual(got.Value, ProgramResultValue{OK: true, Value: o.Inputs[0]}) {
		t.Fatal("typed host result", err, got)
	}
	for _, bad := range []any{
		ProgramRecord{Type: "host/catalog.Box", Fields: map[string]any{"items": []any{ProgramRecord{Type: "host/catalog.Item", Fields: map[string]any{"labels": []any{int64(1)}}}}}},
		ProgramRecord{Type: "host/catalog.Box", Fields: map[string]any{"items": []any{ProgramRecord{Type: "main.Item", Fields: map[string]any{"labels": []any{mark}}}}}},
	} {
		o.Inputs = []any{bad}
		got, err := p.Run(ctx, o)
		if err == nil || got.Stats.HostCalls != 0 || got.Stats.GuestSteps != 0 || calls.Load() != 1 || grants.Load() != 1 || got.Value != nil {
			t.Fatal("bad typed host input executed", err, got)
		}
	}
	// Descriptor declarations did not grant anything.
	o = ProgramRunOptions{Entry: "Fetch", Inputs: []any{ProgramRecord{Type: "host/catalog.Box", Fields: map[string]any{"items": []any{}}}}}
	got, err = p.Run(ctx, o)
	var diag *token.Diagnostic
	if !errors.As(err, &diag) || diag.Code != token.EmbeddedDenied || got.Value != nil || got.Stats.GuestSteps == 0 || got.Stats.HostCalls != 0 {
		t.Fatal("descriptor granted authority", got, err)
	}
}

func TestProgramEffectAllowlist(t *testing.T) {
	ctx := context.Background()
	const source = `pkg main
fun Pure(x: Int) Int { let xs=[x]; xs[0]=x+1; return xs[0] }
fun Loud() Int { Println("x"); return 1 }
fun Apply(f) { f() }
fun Unknown(x: Int) Int { Apply(x); return 1 }
`
	for _, tc := range []struct {
		entry   string
		allowed []string
		ok      bool
		unknown bool
	}{
		{"Pure", []string{}, true, false}, {"Loud", []string{}, false, false}, {"Loud", []string{"stdout.write"}, true, false},
		{"Unknown", nil, true, true}, {"Unknown", []string{}, false, false}, {"Loud", []string{"stdout.write", "stdout.write"}, false, false},
	} {
		p, err := CompileProgram(ctx, CompileOptions{Source: source, Entrypoints: []string{tc.entry}, AllowedEffects: tc.allowed})
		if (err == nil) != tc.ok {
			t.Fatal(tc, err)
		}
		if tc.ok && p.Descriptor().Entrypoints[0].Effects.Unknown != tc.unknown {
			t.Fatal(tc, p.Descriptor())
		}
	}
}

func TestProgramEffectsBeforeFatalOutputAreNotRolledBack(t *testing.T) {
	ctx := context.WithValue(context.Background(), programTestContextKey{}, "effect")
	const source = `pkg main
import (host/catalog, io/text)
fun Entry() List {
    let _ = catalog.Read(catalog.Box{items:[catalog.Item{labels:["effect"]}]})
    let chunk = text.Repeat("x", 524289)
    return [chunk, chunk]
}`
	p, err := CompileProgram(ctx, CompileOptions{Source: source, HostModules: programSchema(), Entrypoints: []string{"Entry"}, AllowedEffects: []string{"catalog.read"}})
	if err != nil {
		t.Fatal(err)
	}
	var calls, grants atomic.Int64
	opts := programHostOptions(t, "effect", true, &calls, &grants)
	opts.Entry = "Entry"
	got, err := p.Run(ctx, opts)
	if err == nil || !strings.Contains(err.Error(), "program output") || got.Value != nil || got.Stats.HostCalls != 1 || calls.Load() != 1 || grants.Load() != 1 || got.Stats.GuestSteps == 0 || got.Stats.OutputBytes != 524289 || got.Stats.BoundarySteps == 0 {
		t.Fatalf("fatal output after effect: %v %+v %d %d", err, got, calls.Load(), grants.Load())
	}
}

func TestProgramDescriptorBindsCompileConfiguration(t *testing.T) {
	ctx := context.Background()
	const source = `pkg main
import host/catalog
fun Private(x: catalog.Box) Result {return catalog.Read(x)}
fun Entry(x: Int) Int {return x}
`
	// Retain a real declared host signature even if unused by the entry.
	base := CompileOptions{Source: source, HostModules: programSchema(), Entrypoints: []string{"Entry"}}
	p, err := CompileProgram(ctx, base)
	if err != nil {
		t.Fatal(err)
	}
	d := p.Descriptor()
	changes := []CompileOptions{base, base, base}
	changes[0].AllowedEffects = []string{}
	changes[1].HostModules = programSchema()
	changes[1].HostModules[0].Records[0].Fields[0].Type = "List<Int>"
	changes[2].Source = source + "\n// different snapshot\n"
	for i, opts := range changes {
		q, err := CompileProgram(ctx, opts)
		if err != nil {
			t.Fatal(i, err)
		}
		qd := q.Descriptor()
		if qd.ProgramSHA256 == d.ProgramSHA256 {
			t.Fatal("configuration not digested", i)
		}
		if i < 2 && qd.SourceSHA256 != d.SourceSHA256 {
			t.Fatal("source digest included config")
		}
		if i == 2 && qd.SourceSHA256 == d.SourceSHA256 {
			t.Fatal("source digest unchanged")
		}
	}
}

func TestProgramRequiredRecordBoundary(t *testing.T) {
	ctx := context.Background()
	const source = `pkg main
import (datetime as dt, host/catalog)
record UnsupportedSet { tags: Set }
record UnsupportedTimestamp { at: dt.Timestamp }
record WrappedSet { nested: UnsupportedSet }
record WrappedTimestamp { nested: UnsupportedTimestamp }
record NestedHost { box: catalog.Box }
record Dynamic { values: List }
fun SetInput(x: WrappedSet) Int { return 1 }
fun TimeInput(x: WrappedTimestamp) Int { return 1 }
fun SetOutput() WrappedSet { return WrappedSet { nested: UnsupportedSet { tags: {1} } } }
fun TimeOutput() WrappedTimestamp { return WrappedTimestamp { nested: UnsupportedTimestamp { at: dt.Now() } } }
fun DirectSetOutput() UnsupportedSet { return UnsupportedSet { tags: {1} } }
fun HostIdentity(x: NestedHost) NestedHost { return x }
fun DynamicIdentity(x: Dynamic) Dynamic { return x }
`
	for name, field := range map[string]string{
		"SetInput":        "main.UnsupportedSet.tags of kind Set",
		"TimeInput":       "main.UnsupportedTimestamp.at of kind dt.Timestamp",
		"SetOutput":       "main.UnsupportedSet.tags of kind Set",
		"TimeOutput":      "main.UnsupportedTimestamp.at of kind dt.Timestamp",
		"DirectSetOutput": "main.UnsupportedSet.tags of kind Set",
	} {
		_, err := CompileProgram(ctx, CompileOptions{Source: source, HostModules: programSchema(), Entrypoints: []string{name}})
		var d *token.Diagnostic
		if !errors.As(err, &d) || d.Code != token.InvalidEmbedConfig || !strings.Contains(d.Message, field) {
			t.Fatalf("%s: %v", name, err)
		}
	}
	p, err := CompileProgram(ctx, CompileOptions{Source: source, HostModules: programSchema(), Entrypoints: []string{"HostIdentity", "DynamicIdentity"}})
	if err != nil {
		t.Fatal(err)
	}
	values := map[string]ProgramRecord{
		"HostIdentity":    {Type: "main.NestedHost", Fields: map[string]any{"box": ProgramRecord{Type: "host/catalog.Box", Fields: map[string]any{"items": []any{ProgramRecord{Type: "host/catalog.Item", Fields: map[string]any{"labels": []any{"ok"}}}}}}}},
		"DynamicIdentity": {Type: "main.Dynamic", Fields: map[string]any{"values": []any{int64(1), nil}}},
	}
	for name, input := range values {
		got, err := p.Run(ctx, ProgramRunOptions{Entry: name, Inputs: []any{input}})
		if err != nil || !reflect.DeepEqual(got.Value, input) {
			t.Fatal(name, err, got)
		}
	}
	// Required record cycles are already rejected by the ordinary checker.
	_, err = CompileProgram(ctx, CompileOptions{Source: `pkg main
record A { b: B }
record B { a: A }
fun Step(x: A) A { return x }`, Entrypoints: []string{"Step"}})
	if err == nil || !strings.Contains(err.Error(), "required record-field cycle") {
		t.Fatal(err)
	}
	// Untyped/generic fields are not statically impossible. A dynamic
	// unsupported value still fails at the boundary, never escapes.
	p, err = CompileProgram(ctx, CompileOptions{Source: `pkg main
record Dynamic { values: List }
fun Step() Dynamic { return Dynamic { values: [{1}] } }`, Entrypoints: []string{"Step"}})
	if err != nil {
		t.Fatal(err)
	}
	got, err := p.Run(ctx, ProgramRunOptions{Entry: "Step"})
	if err == nil || got.Value != nil || !strings.Contains(err.Error(), "Set is not a supported output") {
		t.Fatal(err, got)
	}
}

func TestProgramContainerStepPreflight(t *testing.T) {
	ctx := context.Background()
	const source = `pkg main
record Box { left: Int, right: Int }
fun EchoList(x: List) List {return x}
fun EchoTuple(x: Tuple) Tuple {return x}
fun EchoRecord(x: Box) Box {return x}
fun EchoDict(x: Dict) Dict {return x}
`
	p, err := CompileProgram(ctx, CompileOptions{Source: source, Entrypoints: []string{"EchoList", "EchoTuple", "EchoRecord", "EchoDict"}})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name                string
		value               any
		rootSteps, children int
	}{
		{"EchoList", []any{int64(1), int64(2)}, 1, 2},
		{"EchoTuple", ProgramTuple{Items: []any{int64(1), int64(2)}}, 1, 2},
		{"EchoRecord", ProgramRecord{Type: "main.Box", Fields: map[string]any{"left": int64(1), "right": int64(2)}}, 2, 2},
		{"EchoDict", ProgramDict{Entries: []ProgramDictEntry{{int64(1), int64(2)}, {int64(3), int64(4)}}}, 1, 4},
	} {
		t.Run(tc.name, func(t *testing.T) {
			opts := ProgramRunOptions{Entry: tc.name, Inputs: []any{tc.value}}
			good, err := p.Run(ctx, opts)
			if err != nil || !reflect.DeepEqual(tc.value, good.Value) {
				t.Fatal(err, good)
			}
			// Enough steps for the root and some, but not all, children.
			// Before this fix one or more child nodes would be converted.
			opts.MaxSteps = tc.rootSteps + tc.children - 1
			got, err := p.Run(ctx, opts)
			var d *token.Diagnostic
			if !errors.As(err, &d) || d.Code != token.EmbeddedStepLimit || got.Value != nil || got.Stats.InputNodes != 1 || got.Stats.BoundarySteps != tc.rootSteps || got.Stats.GuestSteps != 0 {
				t.Fatal("input preflight", err, got)
			}
			inputSteps := good.Stats.Steps - good.Stats.GuestSteps
			// Echo has symmetric input/output trees and therefore charges.
			inputSteps /= 2
			opts.MaxSteps = inputSteps + good.Stats.GuestSteps + tc.rootSteps + tc.children - 1
			got, err = p.Run(ctx, opts)
			if !errors.As(err, &d) || d.Code != token.EmbeddedStepLimit || got.Value != nil || got.Stats.OutputNodes != 1 || got.Stats.BoundarySteps != inputSteps+tc.rootSteps || got.Stats.GuestSteps != good.Stats.GuestSteps {
				t.Fatal("output preflight", err, got)
			}
			opts.MaxSteps = good.Stats.Steps
			got, err = p.Run(ctx, opts)
			if err != nil || !reflect.DeepEqual(good, got) {
				t.Fatal("exact successful limit", err, got, good)
			}
			opts.MaxSteps++
			got, err = p.Run(ctx, opts)
			if err != nil || !reflect.DeepEqual(good, got) {
				t.Fatal("above successful limit", err, got, good)
			}
		})
	}
	// Also reject top-level argument backing allocation before converting
	// even the first argument when their minimum node cost cannot fit.
	p, err = CompileProgram(ctx, CompileOptions{Source: `pkg main
fun Step(x: Int, y: Int) Int {return x+y}`, Entrypoints: []string{"Step"}})
	if err != nil {
		t.Fatal(err)
	}
	got, err := p.Run(ctx, ProgramRunOptions{Entry: "Step", Inputs: []any{int64(1), int64(2)}, MaxSteps: 1})
	var d *token.Diagnostic
	if !errors.As(err, &d) || d.Code != token.EmbeddedStepLimit || got.Stats != (ProgramStats{}) || got.Value != nil {
		t.Fatal(err, got)
	}
}

func TestProgramEntryNamesBounds(t *testing.T) {
	for _, names := range [][]string{{strings.Repeat("a", 129)}, {"", "A"}, {"A", "A"}, {strings.Repeat("a", 129), strings.Repeat("a", 130)}} {
		if _, err := programEntryNames(names); err == nil {
			t.Fatal("accepted invalid names")
		}
	}
	input := []string{"B", strings.Repeat("a", 128), "A"}
	names, err := programEntryNames(input)
	if err != nil || names[0] != "A" || names[1] != "B" || len(names[2]) != 128 || input[0] != "B" {
		t.Fatal(names, input, err)
	}
}

func TestProgramRejectHostLocalMutationLabel(t *testing.T) {
	ctx := context.Background()
	const source = `pkg main
import host/catalog
fun Fetch(x: catalog.Box) Result { return catalog.Read(x) }
fun Pure(x: Int) Int { let xs=[x]; xs[0]=x+1; return xs[0] }`
	// Other declared labels remain recognized and are not pure.
	opts := CompileOptions{Source: source, Entrypoints: []string{"Fetch"}, HostModules: programSchema(), AllowedEffects: []string{"catalog.read", "catalog.audit"}}
	opts.HostModules[0].Functions[0].Effects = []string{"catalog.read", "catalog.audit"}
	p, err := CompileProgram(ctx, opts)
	if err != nil {
		t.Fatal(err)
	}
	report := p.Descriptor().Entrypoints[0].Effects
	if report.Pure || !reflect.DeepEqual(report.Effects, []string{"catalog.audit", "catalog.read"}) {
		t.Fatal(report)
	}
	// Legitimate guest-local mutation remains pure under an empty allowlist.
	opts.Entrypoints, opts.AllowedEffects = []string{"Pure"}, []string{}
	p, err = CompileProgram(ctx, opts)
	if err != nil || !p.Descriptor().Entrypoints[0].Effects.Pure {
		t.Fatal(err)
	}
	got, err := p.Run(ctx, ProgramRunOptions{Entry: "Pure", Inputs: []any{int64(41)}})
	if err != nil || got.Value != int64(42) {
		t.Fatal(err, got)
	}
	opts.Entrypoints = []string{"Fetch"}
	for _, labels := range [][]string{{"mutation.local"}, {"catalog.read", "mutation.local"}} {
		opts.HostModules[0].Functions[0].Effects = labels
		for _, allowed := range [][]string{nil, {}, {"mutation.local"}, {"catalog.read", "mutation.local"}} {
			opts.AllowedEffects = allowed
			p, err := CompileProgram(ctx, opts)
			var d *token.Diagnostic
			if p != nil || !errors.As(err, &d) || d.Code != token.InvalidEmbedConfig || !strings.Contains(d.Message, "mutation.local is reserved") {
				t.Fatalf("accepted reserved label %v with allowlist %v: %v", labels, allowed, err)
			}
		}
	}
}

func TestProgramNominalLookupLabelsRemainMetered(t *testing.T) {
	ctx := context.Background()
	p, err := CompileProgram(ctx, CompileOptions{Source: `pkg main
enum Kind { Yes }
record Item { label: String, kind: Kind }
fun Echo(x: Item) Item {return x}`, Entrypoints: []string{"Echo"}})
	if err != nil {
		t.Fatal(err)
	}
	text := strings.Repeat("x", 17)
	input := ProgramRecord{Type: strings.Clone("main.Item"), Fields: map[string]any{
		"label": text, "kind": ProgramEnum{Type: strings.Clone("main.Kind"), Variant: strings.Clone("Yes")},
	}}
	opts := ProgramRunOptions{Entry: "Echo", Inputs: []any{input}}
	got, err := p.Run(ctx, opts)
	bytes := len("main.Item") + len("label") + len(text) + len("kind") + len("main.Kind") + len("Yes")
	if err != nil || !reflect.DeepEqual(input, got.Value) || got.Stats.InputBytes != bytes || got.Stats.OutputBytes != bytes || got.Stats.InputNodes != 3 || got.Stats.OutputNodes != 3 || got.Stats.BoundarySteps != 20 {
		t.Fatal(err, got)
	}
	opts.MaxSteps = got.Stats.Steps
	repeat, err := p.Run(ctx, opts)
	if err != nil || !reflect.DeepEqual(got, repeat) {
		t.Fatal(err, repeat)
	}
	opts.MaxSteps = 0
	for _, tc := range []struct{ typ, enum, variant, message string }{
		{"main.\xff", "main.Kind", "Yes", "invalid UTF-8 string"},
		{"main.Item", "main.\xff", "Yes", "invalid UTF-8 string"},
		{"main.Item", "main.Kind", "\xff", "invalid UTF-8 string"},
		{"main.Missing", "main.Kind", "Yes", "unknown record"},
		{"main.Item", "main.Missing", "Yes", "unknown enum or variant"},
		{"main.Item", "main.Kind", "Missing", "unknown enum or variant"},
	} {
		opts.Inputs = []any{ProgramRecord{Type: tc.typ, Fields: map[string]any{"label": text, "kind": ProgramEnum{Type: tc.enum, Variant: tc.variant}}}}
		got, err := p.Run(ctx, opts)
		var d *token.Diagnostic
		if !errors.As(err, &d) || d.Code != token.InvalidEmbedConfig || !strings.Contains(d.Message, tc.message) || got.Value != nil || got.Stats.GuestSteps != 0 || got.Stats.InputBytes == 0 {
			t.Fatal(tc, err, got)
		}
	}
}

func TestProgramHostBorrowDoesNotEscapeLocal(t *testing.T) {
	ctx := context.Background()
	const source = `pkg main
import host/echo
fun Private() Int { let xs=[1]; let _=echo.See(xs); xs[0]=xs[0]+1; return xs[0] }
fun Shared(xs: List) Int { let _=echo.See(xs); xs[0]=2; return xs[0] }
`
	opts := CompileOptions{Source: source, Entrypoints: []string{"Private"}, AllowedEffects: []string{"echo.read"},
		HostModules: []ProgramHostModule{{Path: "host/echo", Functions: []ProgramHostFunction{{Name: "See", Params: []string{"List<Int>"}, Result: "Int", Effects: []string{"echo.read"}}}}}}
	p, err := CompileProgram(ctx, opts)
	if err != nil {
		t.Fatal(err)
	}
	fx := p.Descriptor().Entrypoints[0].Effects
	if fx.Pure || !reflect.DeepEqual(fx.Effects, []string{"echo.read", "mutation.local"}) {
		t.Fatal(fx)
	}
	// Mutating either host snapshot must not change the guest's fresh list.
	got, err := p.Run(ctx, ProgramRunOptions{Entry: "Private",
		HostGrants: map[string]HostGrant{"host/echo.See": func(_ context.Context, a []any) bool { a[0].([]any)[0] = int64(99); return true }},
		HostBindings: map[string]HostCallback{"host/echo.See": func(_ context.Context, a []any) HostResult {
			if a[0].([]any)[0] != int64(1) {
				t.Error("grant altered callback snapshot")
			}
			a[0].([]any)[0] = int64(88)
			return HostResult{Value: int64(0)}
		}}})
	if err != nil || got.Value != int64(2) || got.Stats.HostCalls != 1 {
		t.Fatal(err, got)
	}
	opts.Entrypoints = []string{"Shared"}
	if _, err := CompileProgram(ctx, opts); err == nil || !strings.Contains(err.Error(), "disallowed effect mutation.shared") {
		t.Fatal(err)
	}
	opts.Entrypoints = []string{"Private"}
	opts.HostModules[0].Functions[0].Effects = []string{"echo.read", "mutation.shared"}
	if _, err := CompileProgram(ctx, opts); err == nil || !strings.Contains(err.Error(), "disallowed effect mutation.shared") {
		t.Fatal(err)
	}
}

func TestProgramMinimumRequiredRecordDepth(t *testing.T) {
	ctx := context.Background()
	// 31 required records plus one scalar = exactly 32 value levels.
	var source strings.Builder
	source.WriteString("pkg main\n")
	for i := 1; i < ProgramValueMaxDepth-1; i++ {
		fmt.Fprintf(&source, "record R%d { child: R%d }\n", i, i+1)
	}
	fmt.Fprintf(&source, "record R%d { leaf: Int }\n", ProgramValueMaxDepth-1)
	source.WriteString("record TooDeep { left: R1, right: R1 }\nfun AValid(x:R1) R1 {return x}\nfun ZInput(x:TooDeep) Int {return 0}\nfun ZOutput() TooDeep {return ZOutput()}\n")
	opts := CompileOptions{Source: source.String(), Entrypoints: []string{"AValid"}}
	p, err := CompileProgram(ctx, opts)
	if err != nil {
		t.Fatal(err)
	}
	var v any = ProgramRecord{Type: fmt.Sprintf("main.R%d", ProgramValueMaxDepth-1), Fields: map[string]any{"leaf": int64(1)}}
	for i := ProgramValueMaxDepth - 2; i >= 1; i-- {
		v = ProgramRecord{Type: fmt.Sprintf("main.R%d", i), Fields: map[string]any{"child": v}}
	}
	got, err := p.Run(ctx, ProgramRunOptions{Entry: "AValid", Inputs: []any{v}})
	if err != nil || !reflect.DeepEqual(got.Value, v) || got.Stats.InputNodes != ProgramValueMaxDepth || got.Stats.OutputNodes != ProgramValueMaxDepth {
		t.Fatal(err, got)
	}
	// AValid sorts first, so the shared R1 subgraph is already memoized.
	// Reusing its depth cannot hide the extra parent level.
	for _, entry := range []string{"ZInput", "ZOutput"} {
		opts.Entrypoints = []string{"AValid", entry}
		p, err := CompileProgram(ctx, opts)
		var d *token.Diagnostic
		if p != nil || !errors.As(err, &d) || d.Code != token.InvalidEmbedConfig || !strings.Contains(d.Message, "nesting depth limit") {
			t.Fatal(entry, err)
		}
	}
	// Unlike an empty List/Dict, a Tuple necessarily has children.
	opts.Source = strings.Replace(source.String(), "leaf: Int", "leaf: Tuple", 1)
	opts.Entrypoints = []string{"AValid"}
	if _, err := CompileProgram(ctx, opts); err == nil || !strings.Contains(err.Error(), "nesting depth limit") {
		t.Fatal("impossible required Tuple depth", err)
	}
	// An empty generic list at the leaf is representable, but any element
	// would be too deep. This remains a runtime boundary check.
	opts.Source = strings.Replace(source.String(), "leaf: Int", "leaf: List", 1)
	opts.Entrypoints = []string{"AValid"}
	p, err = CompileProgram(ctx, opts)
	if err != nil {
		t.Fatal(err)
	}
	v = ProgramRecord{Type: fmt.Sprintf("main.R%d", ProgramValueMaxDepth-1), Fields: map[string]any{"leaf": []any{}}}
	for i := ProgramValueMaxDepth - 2; i >= 1; i-- {
		v = ProgramRecord{Type: fmt.Sprintf("main.R%d", i), Fields: map[string]any{"child": v}}
	}
	got, err = p.Run(ctx, ProgramRunOptions{Entry: "AValid", Inputs: []any{v}})
	if err != nil || !reflect.DeepEqual(got.Value, v) {
		t.Fatal(err, got)
	}
	leaf := v.(ProgramRecord)
	for i := 1; i < ProgramValueMaxDepth-1; i++ {
		leaf = leaf.Fields["child"].(ProgramRecord)
	}
	leaf.Fields["leaf"] = []any{int64(1)}
	got, err = p.Run(ctx, ProgramRunOptions{Entry: "AValid", Inputs: []any{v}})
	if err == nil || got.Value != nil || got.Stats.GuestSteps != 0 || !strings.Contains(err.Error(), "nesting depth exceeded") {
		t.Fatal("dynamic too-deep List", err, got)
	}
	// The ordinary checker still rejects mandatory record cycles.
	_, err = CompileProgram(ctx, CompileOptions{Source: `pkg main
record A { b:B }
record B { a:A }
fun Step(x:A) A {return x}`, Entrypoints: []string{"Step"}})
	if err == nil || !strings.Contains(err.Error(), "required record-field cycle") {
		t.Fatal(err)
	}
}

func TestProgramOutstandingReservations(t *testing.T) {
	ctx := context.Background()
	p, err := CompileProgram(ctx, CompileOptions{Source: `pkg main
import collections/list
fun Echo(x:List) List {return x}
fun Wide() List {
    let child=[]
    for i:=1..9000 {list.Append(child,i)}
    let parent=[child]
    for i:=1..8999 {list.Append(parent,null)}
    return parent
}`, Entrypoints: []string{"Echo", "Wide"}})
	if err != nil {
		t.Fatal(err)
	}
	outer := make([]any, 9000)
	outer[0] = make([]any, 9000)
	got, err := p.Run(ctx, ProgramRunOptions{Entry: "Echo", Inputs: []any{outer}})
	var d *token.Diagnostic
	if !errors.As(err, &d) || d.Code != token.InvalidEmbedConfig || got.Value != nil || got.Stats.InputNodes != 2 || got.Stats.GuestSteps != 0 {
		t.Fatal("wide nested input", err, got)
	}
	got, err = p.Run(ctx, ProgramRunOptions{Entry: "Wide"})
	if !errors.As(err, &d) || d.Code != token.EmbeddedRuntime || got.Value != nil || got.Stats.OutputNodes != 2 || got.Stats.GuestSteps == 0 {
		t.Fatal("wide nested output", err, got)
	}
	// Each container could fit by itself under this step limit, but not
	// together with outstanding sibling slots.
	got, err = p.Run(ctx, ProgramRunOptions{Entry: "Echo", Inputs: []any{[]any{[]any{nil, nil, nil, nil}, nil, nil, nil}}, MaxSteps: 6})
	if !errors.As(err, &d) || d.Code != token.EmbeddedStepLimit || got.Stats.Steps != 2 || got.Value != nil {
		t.Fatal("step reservation", err, got)
	}
	// A valid subsequent invocation is independent and exact-limit works.
	valid := ProgramRunOptions{Entry: "Echo", Inputs: []any{[]any{[]any{int64(1)}, nil}}}
	ok, err := p.Run(ctx, valid)
	if err != nil {
		t.Fatal(err)
	}
	valid.MaxSteps = ok.Stats.Steps
	repeat, err := p.Run(ctx, valid)
	if err != nil || !reflect.DeepEqual(ok, repeat) {
		t.Fatal(err, repeat, ok)
	}
	// Exercise the internal conversion scopes directly in both directions;
	// the outstanding count must unwind even on fatal errors.
	for _, output := range []bool{false, true} {
		var stats ProgramStats
		m := machine{}
		b := programBoundary{p: p, m: &m, stats: &stats, output: output}
		func() {
			defer func() {
				if recover() == nil {
					t.Error("expected nested reservation rejection")
				}
			}()
			if output {
				items := make([]any, 9000)
				items[0] = &list{boxed: make([]any, 9000)}
				b.out(&list{boxed: items}, nil, 0)
			} else {
				b.into(outer, nil, 0)
			}
		}()
		if b.pendingNodes != 0 || b.stats.BoundarySteps != 2 {
			t.Fatal("reservation did not unwind", output, b.pendingNodes, *b.stats)
		}
	}
}
