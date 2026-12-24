package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nutria-lang/nutriac/token"
)

// writeProgram writes a source tree and returns the path of main.nutria.
func writeProgram(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for name, body := range files {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	return filepath.Join(root, "main.nutria")
}

func TestForeignSyntaxHints(t *testing.T) {
	for _, tc := range []struct {
		name, source, code, message, hint string
		span                              token.Span
	}{
		{"else if", "pkg main\nfun Main() {\n    if false {\n    } else if true {\n    }\n}\n",
			token.Unexpected, "expected {, found if", `Use "elseif" instead of "else if".`, token.Span{4, 12, 4, 14}},
		{"no subprocess package", "pkg main\nimport \"os/exec\"\nfun Main() { exec.Command(\"ls\") }\n",
			token.UnresolvedImport, `cannot resolve "os/exec"`, `No standard package "os/exec" exists. Nutria has no subprocess API.`, token.Span{2, 8, 2, 8}},
		{"closest package", "pkg main\nimport strings\nfun Main() {}\n",
			token.UnresolvedImport, `cannot resolve "strings"`, `No standard package "strings" exists. The closest is "io/text".`, token.Span{2, 8, 2, 8}},
		{"aliased import", "pkg main\nimport \"encoding/json\" as j\nfun Main() { j.Dumps(1) }\n",
			token.UnresolvedImport, `cannot resolve "encoding/json"`, `No standard package "encoding/json" exists. The closest is "enc/json".`, token.Span{2, 27, 2, 27}},
		{"unknown export", "pkg main\nimport io/text\nfun Main() { text.Spilt(\"a b\", \" \") }\n",
			token.UndefinedName, "does not export Spilt", `Did you mean "Split"?`, token.Span{3, 19, 3, 24}},
		{"aliased export", "pkg main\nimport collections/list as l\nfun Main() { l.Apend([], 1) }\n",
			token.UndefinedName, "does not export Apend", `Did you mean "Append"?`, token.Span{3, 16, 3, 21}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := writeFixture(t, tc.source)
			for _, mode := range [][]string{nil, {"--check"}} {
				var out, machine, text bytes.Buffer
				args := append(append([]string{}, mode...), "--diagnostic-format=json", path)
				if rc := runCLI(args, &out, &machine); rc != 1 || out.Len() != 0 {
					t.Fatalf("%v: status %d, stdout %q, stderr %q", mode, rc, &out, &machine)
				}
				var d wireDiagnostic
				if err := json.Unmarshal(machine.Bytes(), &d); err != nil {
					t.Fatalf("%v: %q: %v", mode, &machine, err)
				}
				if d.Code != tc.code || d.Hint != tc.hint || !strings.Contains(d.Message, tc.message) || d.Span == nil || *d.Span != tc.span {
					t.Fatalf("%v: %+v span %v", mode, d, d.Span)
				}
				args = append(append([]string{}, mode...), "--color=never", path)
				if rc := runCLI(args, &out, &text); rc != 1 || out.Len() != 0 ||
					!strings.HasSuffix(text.String(), "\nhint: "+tc.hint+"\n") || strings.Count(text.String(), "hint:") != 1 {
					t.Fatalf("%v: status %d, stdout %q, stderr %q", mode, rc, &out, &text)
				}
			}
		})
	}
}

func TestForeignSyntaxHintsInTestRunsAndFmt(t *testing.T) {
	for _, tc := range []struct{ source, hint string }{
		{"pkg main\nfun Main() {}\ntest \"x\" {\n    if false {\n    } else if true {\n    }\n}\n", `Use "elseif" instead of "else if".`},
		{"pkg main\nimport subprocess\nfun Main() {}\ntest \"x\" {}\n", `No standard package "subprocess" exists. Nutria has no subprocess API.`},
		{"pkg main\nimport math\nfun Main() {}\ntest \"x\" { math.Sqr(4) }\n", `Did you mean "Sqrt"?`},
	} {
		path := writeFixture(t, tc.source)
		var out, stderr bytes.Buffer
		if rc := runCLI([]string{"test", "--diagnostic-format=json", path}, &out, &stderr); rc == 0 ||
			!strings.Contains(out.String()+stderr.String(), jsonString(t, tc.hint)) {
			t.Fatalf("status %d, stdout %q, stderr %q", rc, &out, &stderr)
		}
	}
	path := writeFixture(t, "pkg main\nfun Main() {\n    if false {\n    } else if true {\n    }\n}\n")
	var out, stderr bytes.Buffer
	if rc := runCLI([]string{"fmt", path}, &out, &stderr); rc != 1 || out.Len() != 0 ||
		!strings.Contains(stderr.String(), `hint: Use "elseif" instead of "else if".`) {
		t.Fatalf("status %d, stdout %q, stderr %q", rc, &out, &stderr)
	}
}

func jsonString(t *testing.T, s string) string {
	t.Helper()
	data, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestImportHintsLeaveLocalPackagesAlone(t *testing.T) {
	// Local packages with familiar names keep importing and running.
	path := writeProgram(t, map[string]string{
		"main.nutria":       "pkg main\nimport os\nimport strings\nimport \"os/exec\"\nfun Main() { Println(os.Name(), strings.Name(), exec.Name()) }\n",
		"os/os.nutria":      "pkg os\nfun Name() { return \"os\" }\n",
		"os/exec/e.nutria":  "pkg exec\nfun Name() { return \"exec\" }\n",
		"strings/s.nutria":  "pkg strings\nfun Name() { return \"strings\" }\n",
		"unrelated.txt":     "",
		"helpers/h.nutria":  "pkg helpers\n",
		"strings/README.md": "",
	})
	var out, stderr bytes.Buffer
	if rc := runCLI([]string{path}, &out, &stderr); rc != 0 || out.String() != "os strings exec\n" || stderr.Len() != 0 {
		t.Fatalf("status %d, stdout %q, stderr %q", rc, &out, &stderr)
	}

	// Failures that point at the local tree are not missing standard packages.
	for _, tc := range []struct {
		name, imported string
		files          map[string]string
	}{
		{"plain typo", "helprs", map[string]string{"helpers/h.nutria": "pkg helpers\n"}},
		{"typo near a familiar name", "tim", map[string]string{"times/t.nutria": "pkg times\n"}},
		{"missing child of a local package", "os/exec", map[string]string{"os/os.nutria": "pkg os\n"}},
		{"missing child of a local directory", "io/ioutil", map[string]string{"io/notes.txt": ""}},
		{"local file as the first segment", "os/exec", map[string]string{"os": ""}},
		{"empty local directory", "strings", map[string]string{"strings/README.md": ""}},
		{"local file in the way", "strings", map[string]string{"strings": ""}},
		{"nested familiar name", "helpers/strings", map[string]string{"helpers/h.nutria": "pkg helpers\n"}},
		{"longer path", "os/exec/more", nil},
		{"unknown name", "widgets", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			files := map[string]string{"main.nutria": "pkg main\nimport \"" + tc.imported + "\" as x\nfun Main() {}\n"}
			for name, body := range tc.files {
				files[name] = body
			}
			path := writeProgram(t, files)
			for _, args := range [][]string{{"--check"}, nil} {
				var out, stderr bytes.Buffer
				rc := runCLI(append(args, "--diagnostic-format=json", path), &out, &stderr)
				var d wireDiagnostic
				if rc != 1 || json.Unmarshal(stderr.Bytes(), &d) != nil || d.Code != token.UnresolvedImport || d.Hint != "" {
					t.Fatalf("%v: status %d, stderr %q", args, rc, &stderr)
				}
			}
		})
	}
}

func TestImportHintSkipsADanglingLocalLink(t *testing.T) {
	// The link itself is in the local tree, even though its target is not.
	path := writeProgram(t, map[string]string{"main.nutria": "pkg main\nimport \"os/exec\"\nfun Main() {}\n"})
	if err := os.Symlink("nowhere", filepath.Join(filepath.Dir(path), "os")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	var out, stderr bytes.Buffer
	rc := runCLI([]string{"--check", "--diagnostic-format=json", path}, &out, &stderr)
	var d wireDiagnostic
	if rc != 1 || json.Unmarshal(stderr.Bytes(), &d) != nil || d.Code != token.UnresolvedImport || d.Hint != "" {
		t.Fatalf("status %d, stderr %q", rc, &stderr)
	}
}

func TestImportHintNextToSimilarLocalNames(t *testing.T) {
	// Only the path's own first segment counts, not a name that resembles it.
	path := writeProgram(t, map[string]string{
		"main.nutria":    "pkg main\nimport log\nimport time\nfun Main() {}\n",
		"logs/app.log":   "",
		"times/t.nutria": "pkg times\n",
	})
	var out, stderr bytes.Buffer
	rc := runCLI([]string{"--check", "--diagnostic-format=json", path}, &out, &stderr)
	for _, want := range []string{`No standard package "log" exists.`, `No standard package "time" exists. The closest is "datetime".`} {
		if rc != 1 || !strings.Contains(stderr.String(), jsonString(t, want)) {
			t.Fatalf("status %d, want %q in %q", rc, want, &stderr)
		}
	}
}

func TestImportHintFromNestedPackage(t *testing.T) {
	path := writeProgram(t, map[string]string{
		"main.nutria":    "pkg main\nimport lib\nfun Main() { lib.Do() }\n",
		"lib/lib.nutria": "pkg lib\nimport regexp\nimport io/text\nfun Do() { text.Lowr(\"A\") }\n",
	})
	var out, stderr bytes.Buffer
	rc := runCLI([]string{"--check", "--diagnostic-format=json", path}, &out, &stderr)
	for _, want := range []string{`No standard package "regexp" exists. The closest is "regex".`, `Did you mean "Lower"?`} {
		if rc != 1 || !strings.Contains(stderr.String(), jsonString(t, want)) {
			t.Fatalf("status %d, want %q in %q", rc, want, &stderr)
		}
	}
}

func TestExportHints(t *testing.T) {
	name48 := "A" + strings.Repeat("b", 47)
	lib := "pkg lib\nfun Count() {}\nfun helper() {}\nfun Überall() {}\nfun Tally() {}\nfun Rally() {}\nenum Color { Red, Blue }\nenum Shade { Dark }\nfun Shades() {}\nfun Colors() {}\nenum Level { Low }\nfun Tip() {}\nfun Up() {}\nenum mode { On }\n" +
		"fun " + name48 + "() {}\n"
	for _, tc := range []struct{ name, expr, hint string }{
		{"user package", "lib.Cont()", `Did you mean "Count"?`},
		{"wrong case", "lib.count()", `Did you mean "Count"?`},
		{"Unicode", "lib.Uberall()", `Did you mean "Überall"?`},
		{"value reference", "Println(lib.Cuont)", `Did you mean "Count"?`},
		{"ambiguous", "lib.Bally()", ""},
		{"only private neighbour", "lib.Xelper()", ""},
		{"private itself", "lib.helper()", ""},
		{"too short", "lib.Co()", ""},
		{"no neighbour", "lib.Unrelated()", ""},
		{"enum", "Println(lib.Colr.Red)", `Did you mean "Color"?`},
		{"private enum neighbour", "Println(lib.Mode.On)", ""},
		{"enum beside a similar function", "Println(lib.Shads.Dark)", `Did you mean "Shade"?`},
		{"function beside a similar enum", "lib.Colos()", `Did you mean "Colors"?`},
		{"enum beside a plural function", "Println(lib.Colos.Red)", `Did you mean "Color"?`},
		{"enum name in a call", "lib.Levels()", ""},
		{"enum name as a value", "Println(lib.Levl)", ""},
		{"function read through", "Println(lib.Cont.Red)", ""},
		{"enum in a closure", "let f = fun() { return lib.Colr.Red }; Println(f())", `Did you mean "Color"?`},
		{"enum variant called", "lib.Colr.Red()", `Did you mean "Color"?`},
		{"shortest name", "lib.Tap()", `Did you mean "Tip"?`},
		{"two characters", "lib.Uq()", ""},
		{"longest name", "lib.C" + name48[1:] + "()", `Did you mean "` + name48 + `"?`},
		{"one rune too long", "lib." + name48 + "b()", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := writeProgram(t, map[string]string{
				"main.nutria":    "pkg main\nimport lib\nfun Main() { " + tc.expr + " }\n",
				"lib/lib.nutria": lib,
			})
			for _, args := range [][]string{{"--check"}, nil} {
				var out, stderr bytes.Buffer
				rc := runCLI(append(args, "--diagnostic-format=json", path), &out, &stderr)
				var d wireDiagnostic
				if rc != 1 || json.Unmarshal(stderr.Bytes(), &d) != nil || d.Hint != tc.hint {
					t.Fatalf("%v: status %d, want hint %q, stderr %q", args, rc, tc.hint, &stderr)
				}
			}
		})
	}
}

func TestExportHintsStayValidWhenTruncated(t *testing.T) {
	name := strings.Repeat("Ü", 48)
	path := writeProgram(t, map[string]string{
		"main.nutria":    "pkg main\nimport lib\nfun Main() { lib." + name[:len(name)-len("Ü")] + "() }\n",
		"lib/lib.nutria": "pkg lib\nfun " + name + "() {}\n",
	})
	var out, stderr bytes.Buffer
	rc := runCLI([]string{"--diagnostic-format=json", path}, &out, &stderr)
	var d wireDiagnostic
	if rc != 1 || json.Unmarshal(stderr.Bytes(), &d) != nil || len(d.Hint) > 100 ||
		!strings.HasPrefix(d.Hint, `Did you mean "Ü`) || !strings.HasSuffix(d.Hint, "Ü…") {
		t.Fatalf("status %d, stderr %q", rc, &stderr)
	}
}
