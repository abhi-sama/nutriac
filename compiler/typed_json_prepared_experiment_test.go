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
