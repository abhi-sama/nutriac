//go:build nutria_experimental_prepared_program

package nutria_test

import (
	"context"
	"errors"
	"testing"

	nutria "github.com/nutria-lang/nutriac"
)

// Public API smoke test uses only in-memory adapters, so it also runs on
// JavaScript WASM and WASI. The deeper verifier fixtures are native tests.
func TestCompiledProgramPublicAPI(t *testing.T) {
	ctx := context.Background()
	const src = `pkg main
import host/echo
record Box { values: List }
fun Change(x: Box) Box {
    let alias = x.values
    alias[0] = 8
    return x
}
fun Read() Result { return echo.Read() }
`
	p, err := nutria.Compile(ctx, nutria.CompileOptions{Source: src, Entrypoints: []string{"Change", "Read"},
		HostModules:    []nutria.ProgramHostModule{{Path: "host/echo", Functions: []nutria.ProgramHostFunction{{Name: "Read", Result: "String", Effects: []string{"echo.read"}}}}},
		AllowedEffects: []string{"echo.read", "mutation.shared"}})
	if err != nil {
		t.Fatal(err)
	}
	d := p.Descriptor()
	if len(d.Entrypoints) != 2 || len(d.SourceSHA256) != 64 || len(d.ProgramSHA256) != 64 {
		t.Fatal(d)
	}
	x := []any{int64(1)}
	r, err := p.Run(ctx, nutria.ProgramRunOptions{Entry: "Change", Inputs: []any{nutria.ProgramRecord{Type: "main.Box", Fields: map[string]any{"values": x}}}})
	if err != nil {
		t.Fatal(err)
	}
	out := r.Value.(nutria.ProgramRecord)
	if out.Fields["values"].([]any)[0] != int64(8) || x[0] != int64(1) || r.Stats.BoundarySteps == 0 || r.Stats.GuestSteps == 0 {
		t.Fatal(r, x)
	}
	calls := 0
	r, err = p.Run(ctx, nutria.ProgramRunOptions{Entry: "Read",
		HostBindings: map[string]nutria.HostCallback{"host/echo.Read": func(context.Context, []any) nutria.HostResult { calls++; return nutria.HostResult{Value: "hello"} }},
		HostGrants:   map[string]nutria.HostGrant{"host/echo.Read": func(context.Context, []any) bool { return true }}})
	if err != nil || r.Value != (nutria.ProgramResultValue{OK: true, Value: "hello"}) || r.Stats.HostCalls != 1 || calls != 1 {
		t.Fatal(err, r, calls)
	}
	r, err = p.Run(ctx, nutria.ProgramRunOptions{Entry: "Read"})
	var diag *nutria.Diagnostic
	if !errors.As(err, &diag) || diag.Code != "N3020" || r.Value != nil || calls != 1 {
		t.Fatal(err, r, calls)
	}
}

func TestCompiledProgramPublicBoundaryPreflight(t *testing.T) {
	ctx := context.Background()
	p, err := nutria.Compile(ctx, nutria.CompileOptions{Source: `pkg main
fun Echo(x: List) List {return x}`, Entrypoints: []string{"Echo"}})
	if err != nil {
		t.Fatal(err)
	}
	r, err := p.Run(ctx, nutria.ProgramRunOptions{Entry: "Echo", Inputs: []any{[]any{int64(1), int64(2)}}, MaxSteps: 2})
	var d *nutria.Diagnostic
	if !errors.As(err, &d) || r.Value != nil || r.Stats.InputNodes != 1 || r.Stats.BoundarySteps != 1 || r.Stats.GuestSteps != 0 {
		t.Fatal(err, r)
	}
	_, err = nutria.Compile(ctx, nutria.CompileOptions{Source: `pkg main
record Inner {tags: Set}
record Outer {inner: Inner}
fun Step(x: Outer) Outer {return x}`, Entrypoints: []string{"Step"}})
	if !errors.As(err, &d) {
		t.Fatal("accepted impossible record boundary", err)
	}
}
