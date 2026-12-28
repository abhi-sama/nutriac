package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Exercise the generator itself, including its error exit and the guarantee
// that malformed input produces neither a Go file nor a source catalog.
func TestGeneratorChild(t *testing.T) {
	switch os.Getenv("NUTRIA_GENERATOR_TEST_CHILD") {
	case "1":
		generate(false)
	case "check":
		generate(true)
	default:
		return
	}
	os.Exit(0)
}

type documentMap = map[string]any

func findExport(t *testing.T, doc documentMap, path, name string) documentMap {
	t.Helper()
	for _, raw := range doc["packages"].([]any) {
		p := raw.(map[string]any)
		if p["path"] != path {
			continue
		}
		for _, raw := range p["exports"].([]any) {
			e := raw.(map[string]any)
			if e["name"] == name {
				return e
			}
		}
	}
	t.Fatalf("missing %s.%s", path, name)
	return nil
}
func TestGeneratorRejectsMalformedSource(t *testing.T) {
	raw, err := os.ReadFile("../../../compiler/native_docs.json")
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name    string
		mutate  func(documentMap)
		message string
	}{
		{"valid", func(documentMap) {}, ""},
		{"contradictory-parameter-kind", func(d documentMap) {
			findExport(t, d, "io/text", "TryLoad")["arguments"].(map[string]any)["alternatives"] = [][][]string{{{"Int"}}}
		}, "argument rule contradicts declared parameter kind String"},
		{"broader-parameter-kind", func(d documentMap) {
			findExport(t, d, "io/text", "TryLoad")["arguments"].(map[string]any)["alternatives"] = [][][]string{{{"String", "Int"}}}
		}, "argument rule contradicts declared parameter kind String"},
		{"unknown-typed-parameter", func(d documentMap) {
			findExport(t, d, "io/text", "TryLoad")["arguments"].(map[string]any)["alternatives"] = [][][]string{{nil}}
		}, "argument rule contradicts declared parameter kind String"},
		{"contradictory-return-kind", func(d documentMap) {
			findExport(t, d, "io/text", "Split")["contract"].(map[string]any)["returns"] = []documentMap{{"kind": "String"}}
		}, "return shape contradicts declared return kind List"},
		{"unknown-enriched-return-kind", func(d documentMap) {
			findExport(t, d, "io/text", "Split")["declaration"] = "Split(s: String, sep: String) Lsit"
		}, "unknown declared return kind"},
		{"unknown-unenriched-return-kind", func(d documentMap) {
			findExport(t, d, "math", "Abs")["declaration"] = "Abs(x) Lsit"
		}, "unknown declared return kind"},
		{"typed-variadic-wildcard-tail", func(d documentMap) {
			e := findExport(t, d, "builtin", "Print")
			e["declaration"] = "Print(values: String...)"
			e["arguments"].(map[string]any)["alternatives"] = [][][]string{{{"String"}, nil}}
		}, "argument rule contradicts declared parameter kind String"},
		{"typed-variadic-wrong-tail", func(d documentMap) {
			e := findExport(t, d, "builtin", "Print")
			e["declaration"] = "Print(values: String...)"
			e["arguments"].(map[string]any)["alternatives"] = [][][]string{{{"String"}, {"Int"}}}
		}, "argument rule contradicts declared parameter kind String"},
		{"typed-variadic-valid-tail", func(d documentMap) {
			e := findExport(t, d, "builtin", "Print")
			e["declaration"] = "Print(values: String...)"
			e["arguments"].(map[string]any)["alternatives"] = [][][]string{{{"String"}, {"String"}}}
		}, ""},
		{"typed-optional-wrong-default", func(d documentMap) {
			e := findExport(t, d, "io/text", "WordCounts")
			e["declaration"] = `WordCounts(lines, mode: Int = "oops") Dict`
			e["arguments"].(map[string]any)["alternatives"] = [][][]string{{{"text line stream"}, {"Int"}}}
		}, "quoted optional argument requires String"},
		{"typed-optional-valid-default", func(d documentMap) {
			findExport(t, d, "io/text", "WordCounts")["declaration"] = `WordCounts(lines, mode: String = "exact") Dict`
		}, ""},
		{"null-runtime-requirement", func(d documentMap) {
			findExport(t, d, "io/text", "TryLoad")["contract"].(map[string]any)["availability"].(map[string]any)["runtime_requirements"] = documentMap{"backend": nil}
		}, "invalid runtime requirement"},
		{"empty-runtime-requirement", func(d documentMap) {
			findExport(t, d, "io/text", "TryLoad")["contract"].(map[string]any)["availability"].(map[string]any)["runtime_requirements"] = documentMap{"backend": ""}
		}, "invalid runtime requirement"},
		{"valid-quoted-comma", func(d documentMap) {
			findExport(t, d, "io/text", "WordCounts")["declaration"] = `WordCounts(lines, mode = ", ") Dict`
		}, ""},
		{"valid-escaped-quote", func(d documentMap) {
			findExport(t, d, "io/text", "WordCounts")["declaration"] = `WordCounts(lines, mode = "a\", b") Dict`
		}, ""},
		{"missing-conditional", func(d documentMap) {
			delete(findExport(t, d, "io/text", "TryLoad")["contract"].(map[string]any)["capabilities"].(map[string]any)["requirements"].([]any)[0].(map[string]any), "conditional")
		}, "missing or null conditional"},
		{"null-conditional", func(d documentMap) {
			findExport(t, d, "io/text", "TryLoad")["contract"].(map[string]any)["capabilities"].(map[string]any)["requirements"].([]any)[0].(map[string]any)["conditional"] = nil
		}, "missing or null conditional"},
		{"valid-conditional-true", func(d documentMap) {
			findExport(t, d, "io/text", "TryLoad")["contract"].(map[string]any)["capabilities"].(map[string]any)["requirements"].([]any)[0].(map[string]any)["conditional"] = true
		}, ""},
		{"missing-completeness", func(d documentMap) {
			delete(findExport(t, d, "io/text", "TryLoad")["contract"].(map[string]any)["failures"].(map[string]any), "recoverable_complete")
		}, "incomplete contract"},
		{"null-capability-completeness", func(d documentMap) {
			findExport(t, d, "collections/list", "Map")["contract"].(map[string]any)["capabilities"].(map[string]any)["complete"] = nil
		}, "incomplete contract"},
		{"missing-min", func(d documentMap) { delete(findExport(t, d, "math", "Abs")["arguments"].(map[string]any), "min_args") }, "min_args and max_args must be present"},
		{"null-min", func(d documentMap) { findExport(t, d, "math", "Abs")["arguments"].(map[string]any)["min_args"] = nil }, "min_args and max_args must be present"},
		{"missing-max-zero", func(d documentMap) {
			delete(findExport(t, d, "os/cli", "Args")["arguments"].(map[string]any), "max_args")
		}, "min_args and max_args must be present"},
		{"null-max-zero", func(d documentMap) {
			findExport(t, d, "os/cli", "Args")["arguments"].(map[string]any)["max_args"] = nil
		}, "min_args and max_args must be present"},
		{"wrong-explicit-min", func(d documentMap) { findExport(t, d, "math", "Abs")["arguments"].(map[string]any)["min_args"] = 0 }, "argument rule arity differs"},
		{"package-summary-newline", func(d documentMap) { d["packages"].([]any)[0].(map[string]any)["summary"] = "good\nsecond line" }, "invalid package"},
		{"package-summary-raw-delimiter", func(d documentMap) { d["packages"].([]any)[0].(map[string]any)["summary"] = "bad ` text" }, "invalid package"},
		{"package-path-newline", func(d documentMap) { d["packages"].([]any)[0].(map[string]any)["path"] = "builtin\nother" }, "invalid package"},
		{"package-path-raw-delimiter", func(d documentMap) { d["packages"].([]any)[0].(map[string]any)["path"] = "builtin`" }, "invalid package"},
		{"unclosed", func(d documentMap) { findExport(t, d, "math", "Abs")["declaration"] = "Abs(" }, "malformed function signature"},
		{"extra-paren", func(d documentMap) { findExport(t, d, "math", "Abs")["declaration"] = "Abs(x))" }, "malformed parameter"},
		{"invalid-return", func(d documentMap) {
			findExport(t, d, "io/text", "Split")["declaration"] = "Split(s: String, sep: String) List junk"
		}, "malformed function signature"},
		{"optional-not-last", func(d documentMap) { findExport(t, d, "math", "Min")["declaration"] = "Min(a = \"x\", b)" }, "optional or variadic parameter must be last"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var d documentMap
			if err := json.Unmarshal(raw, &d); err != nil {
				t.Fatal(err)
			}
			tc.mutate(d)
			data, err := json.Marshal(d)
			if err != nil {
				t.Fatal(err)
			}
			root := t.TempDir()
			compilerDir := filepath.Join(root, "compiler")
			if err := os.Mkdir(compilerDir, 0755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(compilerDir, "native_docs.json"), data, 0600); err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command(os.Args[0], "-test.run=^TestGeneratorChild$")
			cmd.Dir = compilerDir
			cmd.Env = append(os.Environ(), "NUTRIA_GENERATOR_TEST_CHILD=1")
			out, err := cmd.CombinedOutput()
			outputs := []string{filepath.Join(compilerDir, "doc_native_generated.go"), filepath.Join(compilerDir, "doc_jsonpath_generated.go"), filepath.Join(root, "docs/generated/native-api-catalog.json")}
			if tc.message == "" {
				if err != nil {
					t.Fatalf("valid source: %v %s", err, out)
				}
				for _, p := range outputs {
					if _, err := os.Stat(p); err != nil {
						t.Fatal(err)
					}
				}
				return
			}
			if err == nil || !strings.Contains(string(out), tc.message) {
				t.Fatalf("expected %q: %v %s", tc.message, err, out)
			}
			for _, p := range outputs {
				if _, err := os.Stat(p); !os.IsNotExist(err) {
					t.Fatalf("invalid source emitted %s (%v)", p, err)
				}
			}
		})
	}
}
