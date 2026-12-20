//go:build js && wasm

// Command nutria-playground adapts the compiler to the browser's read-only
// example filesystem. Build with GOOS=js GOARCH=wasm.
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall/js"

	"github.com/nutria-lang/nutriac/compiler"
	"github.com/nutria-lang/nutriac/internal/formatter"
	"github.com/nutria-lang/nutriac/token"
)

const entry = "/lesson/main.nutria"

func main() {
	receive := js.Global().Get("receiveNutriaResult")
	switch js.Global().Get("nutriaMode").String() {
	case "test":
		receive.Invoke(testExample())
		return
	case "format":
		name := js.Global().Get("nutriaFormatName").String()
		source := js.Global().Get("nutriaFormatSource").String()
		if name != filepath.Base(name) || (filepath.Ext(name) != ".nutria" && filepath.Ext(name) != ".nu") {
			receive.Invoke(bad(errors.New("Format requires a Nutria source file.")))
			return
		}
		formatted, err := formatter.Format(name, source)
		if err != nil {
			receive.Invoke(browserDiagnostic(err))
			return
		}
		receive.Invoke(map[string]any{"ok": true, "formatted": formatted})
		return
	}
	var out bytes.Buffer
	if err := compiler.RunWithSource(entry, &out); err != nil {
		receive.Invoke(browserDiagnostic(err))
		return
	}
	receive.Invoke(map[string]any{"ok": true, "output": out.String()})
}

func browserDiagnostic(err error) map[string]any {
	r := bad(err)
	var diag *token.Diagnostic
	if errors.As(err, &diag) {
		r["code"], r["source"], r["hint"] = diag.Code, diag.SourceLine, diag.Hint
	}
	return r
}

func bad(err error) map[string]any {
	return map[string]any{"ok": false, "error": err.Error()}
}

func testExample() map[string]any {
	var manifest struct {
		Fixtures map[string][]string
		HTTP     map[string]map[string]compiler.HTTPTestFixture
		Fatal    []struct {
			Name, Entry, Report string
			Files               []string
		}
	}
	data, err := os.ReadFile("/lesson/.nutria-tests.json")
	if err == nil {
		dec := json.NewDecoder(bytes.NewReader(data))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&manifest); err != nil {
			return bad(fmt.Errorf(".nutria-tests.json: %w", err))
		}
		if dec.Decode(new(any)) != io.EOF {
			return bad(fmt.Errorf(".nutria-tests.json: expected one JSON object"))
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return bad(err)
	}
	plan, err := compiler.DiscoverTests(entry)
	if err != nil {
		return bad(err)
	}
	known := make(map[string]bool)
	for _, name := range plan.Cases {
		known[name] = true
	}
	for name := range manifest.Fixtures {
		if !known[name] {
			return bad(fmt.Errorf("fixtures declared for unknown test %q", name))
		}
	}

	for name := range manifest.HTTP {
		if !known[name] {
			return bad(fmt.Errorf("HTTP fixtures declared for unknown test %q", name))
		}
	}
	// Load all response bodies from the original example filesystem before
	// installing the first test's isolated source and data files.
	responses := make(map[string]compiler.HTTPTestResponses, len(manifest.HTTP))
	httpBodyBytes := 0
	for _, name := range plan.Cases {
		fixture, err := compiler.PrepareHTTPTestResponses(manifest.HTTP[name], func(path string) ([]byte, error) {
			body, err := os.ReadFile("/lesson/" + path)
			httpBodyBytes += len(body)
			if httpBodyBytes > 16<<20 {
				return nil, fmt.Errorf("HTTP fixture bodies exceed 16 MiB per suite")
			}
			return body, err
		})
		if err != nil {
			return bad(fmt.Errorf("test %q: %w", name, err))
		}
		responses[name] = fixture
	}
	rows := make([]any, 0, len(plan.Cases)+len(manifest.Fatal))
	passed, failed := 0, 0
	for _, name := range plan.Cases {
		paths := make([]any, 0, len(plan.Sources)+len(manifest.Fixtures[name]))
		for _, local := range append(append([]string(nil), plan.Sources...), manifest.Fixtures[name]...) {
			if !filepath.IsLocal(local) || local == "." || filepath.Clean(local) != local || strings.ContainsAny(local, "\\:\x00") {
				return bad(fmt.Errorf("unsafe test file path %q", local))
			}
			paths = append(paths, "/lesson/"+local)
		}
		install := js.Global().Get("installIsolatedTestFiles")
		run := func(input *int64) (compiler.TestObservation, error) {
			if message := install.Invoke(paths).String(); message != "" {
				return compiler.TestObservation{}, errors.New(message)
			}
			return compiler.ObserveTestInput(entry, name, io.Discard, input, responses[name])
		}
		status, message := "pass", ""
		row := map[string]any{"name": name}
		if spec, ok := plan.PropertySpecs[name]; ok {
			var failure *compiler.PropertyFailure
			var counts compiler.PropertyCoverage
			counts, failure, err = compiler.CheckProperty(spec, compiler.DefaultPropertySeed, nil, func(input int64) (compiler.TestObservation, error) {
				return run(&input)
			})
			if counts.Attempts != 0 {
				row["coverage"] = map[string]any{"mode": counts.Mode, "attempts": counts.Attempts, "exercised": counts.Exercised}
			}
			if failure != nil {
				err = fmt.Errorf("%w (%s)", err, failure)
				details := map[string]any{"input": failure.Input, "mode": counts.Mode}
				row["property"] = details
				if failure.Seed != "" {
					details["seed"] = failure.Seed
				}
				if failure.ShrunkInput != "" {
					err = fmt.Errorf("%w (smaller input: %s)", err, failure.ShrunkInput)
					details["shrunkInput"] = failure.ShrunkInput
				}
			}
		} else {
			_, err = run(nil)
		}
		if err == nil {
			passed++
		} else {
			failed++
			status, message = "fail", err.Error()
			var diag *token.Diagnostic
			if errors.As(err, &diag) && diag.Code != "" {
				message = diag.Code + " · " + message
			}
		}
		row["status"], row["error"] = status, message
		rows = append(rows, row)
	}
	for _, fixture := range manifest.Fatal {
		rows = append(rows, map[string]any{"name": fixture.Name, "status": "skip", "error": "Process fixtures require the native CLI."})
	}
	return map[string]any{"ok": failed == 0, "rows": rows, "passed": passed, "failed": failed, "skipped": len(manifest.Fatal)}
}
