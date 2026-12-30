//go:build nutria_experimental_typed_json && nutria_experimental_prepared_program && !js && !wasip1

package compiler

import (
	"context"
	"strings"
	"testing"
)

func TestTypedJSONPreparedBoundary(t *testing.T) {
	ctx := context.Background()
	p, err := CompileProgram(ctx, CompileOptions{Source: `pkg main
import (enc/json, core/result)
fun Bad() Result { return json.TryParse("no") }
fun Info() Dict { return result.Details(json.TryParse("no")) }`, Entrypoints: []string{"Bad", "Info"}})
	if err != nil {
		t.Fatal(err)
	}
	_, err = p.Run(ctx, ProgramRunOptions{Entry: "Bad"})
	if err == nil || !strings.Contains(err.Error(), "structured Result details") {
		t.Fatalf("lost details: %v", err)
	}
	_, err = p.Run(ctx, ProgramRunOptions{Entry: "Info"})
	if err != nil {
		t.Fatalf("extract details: %v", err)
	}
}

func TestTypedJSONPreparedDecode(t *testing.T) {
	ctx := context.Background()
	p, err := CompileProgram(ctx, CompileOptions{
		Source: typedFindingSource + `
fun Decode(s: String) Report { return wire.Decode(wire.Parse(s), Report) }
fun Details(s: String) Dict { return result.Details(wire.TryDecode(wire.Parse(s), Report)) }
fun Take(xs: List[Int]) Int { return Len(xs) }
`, Entrypoints: []string{"Decode", "Details", "Take"}})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		r, err := p.Run(ctx, ProgramRunOptions{Entry: "Decode", Inputs: []any{goodReport}})
		if err != nil {
			t.Fatal(err)
		}
		out := r.Value.(ProgramRecord).Fields["findings"].([]any)[0].(ProgramRecord)
		if out.Fields["line"] != int64(9007199254740993) || out.Fields["severity"].(ProgramEnum).Variant != "High" {
			t.Fatal(out)
		}
		out.Fields["line"] = int64(0) // detached from all later prepared runs
	}
	if _, err := p.Run(ctx, ProgramRunOptions{Entry: "Decode", Inputs: []any{"{}"}}); err == nil {
		t.Fatal("invalid report accepted")
	}
	if r, err := p.Run(ctx, ProgramRunOptions{Entry: "Details", Inputs: []any{"{}"}}); err != nil || r.Value == nil {
		t.Fatalf("missing details: %v %v", r, err)
	}
	if _, err := p.Run(ctx, ProgramRunOptions{Entry: "Take", Inputs: []any{[]any{int64(1), "bad"}}}); err == nil {
		t.Fatal("invalid deep input accepted")
	}
}
