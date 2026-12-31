package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/nutria-lang/nutriac/compiler"
)

func runDocCLI(t *testing.T, wantCode int, args ...string) (stdout, stderr string) {
	t.Helper()
	var out, errout bytes.Buffer
	if code := runCLI(append([]string{"doc"}, args...), &out, &errout); code != wantCode {
		t.Fatalf("doc %q: exit %d, stdout %q, stderr %q", args, code, out.String(), errout.String())
	}
	return out.String(), errout.String()
}

func TestDocCLIText(t *testing.T) {
	for _, tc := range []struct{ query, want string }{
		{"strconv.FormatInt", `import strconv
// Convert between numbers and decimal text.

strconv.FormatInt(n: Int) String
    Format as decimal digits.
`},
		{"text.TryLoad", `import io/text
// Read, search, split and format text.

text.TryLoad(path: String) Result
    Read file: recoverable not_found, io_error, invalid_utf8; denied paths fatal.
    Effects: fs.read
    Needs: --allow-read=PATH
`},
		{"text.TryCreate", `import io/text
// Read, search, split and format text.

text.TryCreate(path: String, contents: String) Result
    Create a new file, or return err such as already_exists.
    Effects: fs.create
    Needs: --allow-create=PATH
`},
		{"builtin", `// Functions available without an import.

Len(value) Int
    Count the code points in a String or the entries in a List, Dict or Set.
    Example: Len("é") // 1

Print(values...)
    Write values to stdout with no separators or final newline.
    Effects: stdout.write

Println(values...)
    Write values to stdout, separated by spaces and ending with a newline.
    Effects: stdout.write
`},
	} {
		if out, errout := runDocCLI(t, 0, tc.query); out != tc.want || errout != "" {
			t.Errorf("%s: got %q, stderr %q", tc.query, out, errout)
		}
	}
	out, errout := runDocCLI(t, 0)
	if errout != "" || !strings.HasPrefix(out, "Packages:\n  builtin           Functions available") ||
		!strings.Contains(out, "\n  io/text           Read, search") || !strings.Contains(out, "\npkg main\n") {
		t.Errorf("overview %q, stderr %q", out, errout)
	}
}

func TestDocCLIJSON(t *testing.T) {
	out, errout := runDocCLI(t, 0, "--format=json", "text.TryLoad")
	const want = `{"schema_version":1,"packages":[{"path":"io/text","name":"text","summary":"Read, search, split and format text.","exports":[{"name":"TryLoad","kind":"function","signature":"text.TryLoad(path: String) Result","summary":"Read file: recoverable not_found, io_error, invalid_utf8; denied paths fatal.","effects":["fs.read"],"grant":"--allow-read=PATH","cli":true,"arguments":{"min_args":1,"max_args":1,"alternatives":[[["String"]]]}}]}]}` + "\n"
	// Older schema-v1 consumers still see the same fields, with one
	// optional additive contract object.
	var old, enriched map[string]any
	if json.Unmarshal([]byte(want), &old) != nil || json.Unmarshal([]byte(out), &enriched) != nil {
		t.Fatalf("invalid JSON: %s", out)
	}
	export := enriched["packages"].([]any)[0].(map[string]any)["exports"].([]any)[0].(map[string]any)
	contract, ok := export["contract"].(map[string]any)
	if !ok || contract["returns"] == nil || contract["capabilities"] == nil || contract["availability"] == nil {
		t.Fatalf("missing structured contract: %s", out)
	}
	delete(export, "contract")
	if !reflect.DeepEqual(old, enriched) || errout != "" {
		t.Errorf("changed schema-v1 fields: %s, stderr %q", out, errout)
	}
	out, _ = runDocCLI(t, 0, "--format=json")
	var overview compiler.Documentation
	if err := json.Unmarshal([]byte(out), &overview); err != nil || overview.SchemaVersion != 1 ||
		overview.Example == "" || len(overview.Packages) < 17 || strings.Contains(out, `"exports"`) || strings.Contains(out, `\u003c`) {
		t.Errorf("overview %s: %v", out, err)
	}
	// A function without effects has an empty list, not null.
	if out, _ = runDocCLI(t, 0, "--format=json", "Len"); !strings.Contains(out, `"effects":[],"cli":true`) {
		t.Error(out)
	}
}

func TestDocCLIErrors(t *testing.T) {
	out, errout := runDocCLI(t, 1, "text.Spilt")
	if out != "" || errout != "error[N2001]: package io/text does not export \"Spilt\"\nhint: Did you mean \"Split\"?\n" {
		t.Errorf("stdout %q, stderr %q", out, errout)
	}
	out, errout = runDocCLI(t, 1, "--format=json", "strings.Split")
	if out != "" || errout != `{"code":"N2012","message":"no standard package or builtin is named \"strings.Split\"","hint":"No standard package \"strings\" exists. The closest is \"io/text\"."}`+"\n" {
		t.Errorf("stdout %q, stderr %q", out, errout)
	}
	for _, args := range [][]string{{"--format=xml"}, {"--unknown"}, {"io/text", "Split"}, {"io/text", "--format=json"}, {""}, {"--format=json", ""}} {
		if out, errout := runDocCLI(t, 2, args...); out != "" || !strings.HasPrefix(errout, "usage: nutria doc [OPTIONS] [PACKAGE | PACKAGE.NAME | BUILTIN]\n") {
			t.Errorf("%q: stdout %q, stderr %q", args, out, errout)
		}
	}
	var stderr bytes.Buffer
	if code := runCLI([]string{"doc"}, failingDocWriter{}, &stderr); code != 1 || stderr.String() != "unable to write documentation\n" {
		t.Errorf("write failure: exit %d, stderr %q", code, stderr.String())
	}
}

type failingDocWriter struct{}

func (failingDocWriter) Write([]byte) (int, error) { return 0, errors.New("closed") }

// The language example must stay valid, formatted and true to its comments.
func TestDocExampleProgram(t *testing.T) {
	overview, unknown := compiler.Document("")
	if unknown != nil {
		t.Fatal(unknown)
	}
	entry := writeFixture(t, overview.Example)
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"--check", "--tests", entry}, ""},
		{[]string{"fmt", entry}, overview.Example},
		{[]string{entry}, "skipped 1 invalid_integer\n16 12 4\n12 is high\n"},
	} {
		var out, errout bytes.Buffer
		if code := runCLI(tc.args, &out, &errout); code != 0 || out.String() != tc.want || errout.Len() != 0 {
			t.Errorf("%q: exit %d, stdout %q, stderr %q", tc.args, code, out.String(), errout.String())
		}
	}
	var out, errout bytes.Buffer
	if code := runCLI([]string{"test", entry}, &out, &errout); code != 0 {
		t.Errorf("test: exit %d, stdout %q, stderr %q", code, out.String(), errout.String())
	}
}

func TestDocDescriptorReadDoesNotGrant(t *testing.T) {
	d := t.TempDir()
	entry := filepath.Join(d, "main.nutria")
	if err := os.WriteFile(entry, []byte(`pkg main
import io/text
fun Main() {
    match text.TryLoad("missing.txt") {
        ok(_) { Println("unexpected") }
        err(code, _) { Println(code) }
    }
}
`), 0600); err != nil {
		t.Fatal(err)
	}
	// Looking up the descriptor does not evaluate or provide any grant.
	first, _ := runDocCLI(t, 0, "--format=json", "text.TryLoad")
	for _, tc := range []struct {
		args      []string
		exit      int
		out, code string
	}{
		{[]string{"--diagnostic-format=json", entry}, 1, "", "N3024"},
		{[]string{"--diagnostic-format=json", "--allow-read=missing.txt", entry}, 0, "not_found\n", ""},
	} {
		var out, diag bytes.Buffer
		if rc := runCLI(tc.args, &out, &diag); rc != tc.exit || out.String() != tc.out {
			t.Fatalf("%v: %q %q", tc.args, out.String(), diag.String())
		}
		if tc.code != "" {
			var got wireDiagnostic
			if err := json.Unmarshal(diag.Bytes(), &got); err != nil || got.Code != tc.code {
				t.Fatalf("expected diagnostic %s: %v %q", tc.code, err, diag.String())
			}
		} else if diag.Len() != 0 {
			t.Fatalf("unexpected diagnostics: %q", diag.String())
		}
	}
	last, _ := runDocCLI(t, 0, "--format=json", "text.TryLoad")
	if first != last {
		t.Fatal("descriptor changed with runtime authority")
	}
}
