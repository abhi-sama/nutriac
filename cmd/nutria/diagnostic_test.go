package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/nutria-lang/nutriac/token"
)

func writeFixture(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "main.nutria")
	if err := os.WriteFile(p, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestDiagnosticFormats(t *testing.T) {
	for _, tc := range []struct {
		name, source, line, marked, code, message, hint string
		number, offset                                  int
	}{
		{"unexpected", "pkg main\nfun Main() { Println(]) }\n", "fun Main() { Println(]) }", "]", token.Unexpected, "expected an expression", "", 2, 21},
		{"unknown Unicode tab", "\uFEFFpkg main\r\nfun Main() {\r\n\tlet total = 0\r\n\tPrintln(\"漢é\", totla)\r\n}\r\n", "\tPrintln(\"漢é\", totla)", "totla", token.UndefinedName, "undefined name totla", "Did you mean \"total\"?", 4, 19},
		{"contract", "pkg main\nfun Main() { Need(\"x\" + \"y\") }\nfun Need(n: Int) { Println(\"unreachable\") }\n", "fun Main() { Need(\"x\" + \"y\") }", "\"x\" + \"y\"", token.ContractMismatch, "Need: parameter n expects Int, got String", "", 2, 18},
		{"return contract", "pkg main\nfun Main() { Broken() }\nfun Broken() Int {\n    ret false\n}\n", "    ret false", "ret", token.ReturnContractMismatch, "Broken: return contract expects Int, got Bool", "", 4, 4},
		{"return fallthrough", "pkg main\nfun Main() { Broken() }\nfun Broken() Int {\n    if false { ret 1 }\n}\n", "}", "}", token.ReturnContractMismatch, "Broken: return contract expects Int, no value returned", "", 5, 0},
		{"index", "pkg main\nfun Main() { Println([0][1 + 2]) }\n", "fun Main() { Println([0][1 + 2]) }", "1 + 2", token.IndexBounds, "list index 3 out of bounds", "", 2, 25},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := writeFixture(t, tc.source)
			var out, text, machine bytes.Buffer
			if rc := runCLI([]string{"--color=never", p}, &out, &text); rc != 1 || out.Len() != 0 {
				t.Fatalf("code %d, stdout %q, stderr %q", rc, out.String(), text.String())
			}
			if rc := runCLI([]string{"--diagnostic-format=json", "--color=always", p}, &out, &machine); rc != 1 || out.Len() != 0 {
				t.Fatalf("code %d, stdout %q, stderr %q", rc, out.String(), machine.String())
			}
			var got wireDiagnostic
			if err := json.Unmarshal(machine.Bytes(), &got); err != nil {
				t.Fatal(err)
			}
			start := utf8.RuneCountInString(tc.line[:strings.Index(tc.line, tc.marked)]) + 1
			want := token.Span{int32(tc.number), int32(start), int32(tc.number), int32(start + utf8.RuneCountInString(tc.marked))}
			if got.Span == nil || *got.Span != want || got.Code != tc.code || got.Hint != tc.hint || !strings.Contains(got.Message, tc.message) {
				t.Fatalf("diagnostic %+v span %v, want %v", got, got.Span, want)
			}
			if got.File == "" || !strings.HasSuffix(got.File, "main.nutria") ||
				strings.Count(machine.String(), "\n") != 1 || strings.Contains(machine.String(), "\\u001b") ||
				strings.Contains(machine.String(), "sourceLine") || machine.Len() > 350 {
				t.Fatalf("bad JSON line (%d bytes): %q", machine.Len(), machine.String())
			}
			lines := strings.Split(text.String(), "\n")
			wantCaret := "  | " + strings.Repeat(" ", tc.offset) + strings.Repeat("^", utf8.RuneCountInString(tc.marked))
			if len(lines) < 4 || !strings.Contains(lines[0], "error["+tc.code+"]") || lines[2] != wantCaret || strings.Contains(text.String(), "\x1b") {
				t.Fatalf("human output %q; want underline %q", text.String(), wantCaret)
			}
			t.Logf("text=%d bytes JSON=%d bytes", text.Len(), machine.Len())
		})
	}
}

func TestColorIsOptionalAndDoesNotLeakSourceEscapes(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	p := writeFixture(t, "pkg main\nfun Main() { Println(]) }\n")
	for _, mode := range []string{"auto", "never", "always"} {
		var out, err bytes.Buffer
		if rc := runCLI([]string{"--color=" + mode, p}, &out, &err); rc != 1 || strings.Contains(err.String(), "\x1b[1;31m") != (mode == "always") {
			t.Fatalf("mode %q code %d: %q", mode, rc, err.String())
		}
	}
	var out bytes.Buffer
	writeDiagnostic(&out, &token.Diagnostic{At: token.Pos{File: "main.nutria", Line: 2, Column: 305}, SourceLine: strings.Repeat("a", 300) + "\x1b[31m" + strings.Repeat("x", 1000), Message: strings.Repeat("漢", 1000)}, "text", false)
	if strings.Contains(out.String(), "\x1b") || out.Len() > 650 || !strings.Contains(out.String(), "…") {
		t.Fatalf("unsafe or unbounded output (%d bytes)", out.Len())
	}
}

func TestJSONSuccessLeavesProgramOutputAlone(t *testing.T) {
	p := writeFixture(t, "pkg main\nfun Main() { Println(\"ok\") }\n")
	var out, err bytes.Buffer
	if status := runCLI([]string{"--diagnostic-format=json", p}, &out, &err); status != 0 || out.String() != "ok\n" || err.Len() != 0 {
		t.Fatalf("status %d, %q, %q", status, out.String(), err.String())
	}
}

func TestUnclosedCallPointsBeforeNextBlockBoundary(t *testing.T) {
	p := writeFixture(t, "pkg main\nfun Main() {\n  if false {\n    Println(\"kid!\"\n  } else {\n    Println(\"adult!\")\n  }\n}\n")
	var stdout, human, agent bytes.Buffer
	if code := runCLI([]string{"--color=never", p}, &stdout, &human); code != 1 || stdout.Len() != 0 {
		t.Fatalf("exit %d, stdout %q, stderr %q", code, stdout.String(), human.String())
	}
	if !strings.Contains(human.String(), ":4:19: error[N1001]: expected ')' before \"}\"") ||
		!strings.Contains(human.String(), "4 |     Println(\"kid!\"\n  | "+strings.Repeat(" ", 18)+"^\n") {
		t.Fatalf("unexpected human diagnostic: %q", human.String())
	}
	if code := runCLI([]string{"--diagnostic-format=json", p}, &stdout, &agent); code != 1 || stdout.Len() != 0 {
		t.Fatalf("exit %d, stdout %q, stderr %q", code, stdout.String(), agent.String())
	}
	var diagnostic wireDiagnostic
	want := token.Span{4, 19, 4, 19}
	if err := json.Unmarshal(agent.Bytes(), &diagnostic); err != nil || diagnostic.Code != token.Unexpected ||
		diagnostic.Span == nil || *diagnostic.Span != want || diagnostic.Message != "expected ')' before \"}\"" {
		t.Fatalf("unexpected machine diagnostic: %q, %v", agent.String(), err)
	}
}

func TestConditionColonPointsToOperatorInBothFormats(t *testing.T) {
	p := writeFixture(t, "pkg main\nfun Main() {\n  let age = 20\n  if age < 2 {\n    Println(\"baby\")\n  } elseif age : 2 && age < 18 {\n    Println(\"kid\")\n  }\n}\n")
	var stdout, human, agent bytes.Buffer
	if code := runCLI([]string{"--color=never", p}, &stdout, &human); code != 1 || stdout.Len() != 0 {
		t.Fatalf("exit %d, stdout %q, stderr %q", code, stdout.String(), human.String())
	}
	if !strings.Contains(human.String(), ":6:16: error[N1001]: unexpected ':' in condition") ||
		!strings.Contains(human.String(), "  | "+strings.Repeat(" ", 15)+"^\n") ||
		!strings.Contains(human.String(), "hint: Use a comparison operator") {
		t.Fatalf("unexpected human diagnostic: %q", human.String())
	}
	if code := runCLI([]string{"--diagnostic-format=json", p}, &stdout, &agent); code != 1 || stdout.Len() != 0 {
		t.Fatalf("exit %d, stdout %q, stderr %q", code, stdout.String(), agent.String())
	}
	var diagnostic wireDiagnostic
	want := token.Span{6, 16, 6, 17}
	if err := json.Unmarshal(agent.Bytes(), &diagnostic); err != nil || diagnostic.Code != token.Unexpected ||
		diagnostic.Span == nil || *diagnostic.Span != want || !strings.Contains(diagnostic.Hint, "comparison operator") {
		t.Fatalf("unexpected machine diagnostic: %q, %v", agent.String(), err)
	}
}

func TestRuntimeDiagnosticCodes(t *testing.T) {
	for _, tc := range []struct{ body, code, message string }{
		{"for true {}", "N3034", "configured limit: 100"},
		{"Println(1 / 0)", "N3035", "division by zero"},
		{"Println(1.0 / -0.0)", "N3035", "division by zero"},
		{"let n = 1; n /= 0", "N3035", "division by zero"},
		{"let xs = [1]; xs[0] %= 0", "N3035", "division by zero"},
		{`let _ = text.TryCreate("out", "hi")`, "N3036", "did not grant filesystem create access"},
	} {
		t.Run(tc.body, func(t *testing.T) {
			path := writeFixture(t, "pkg main\nimport io/text\nfun Main() { "+tc.body+" }\n")
			var out, stderr bytes.Buffer
			status := runCLI([]string{"--diagnostic-format=json", "--max-steps=100", path}, &out, &stderr)
			var d wireDiagnostic
			if status != 1 || out.Len() != 0 || json.Unmarshal(stderr.Bytes(), &d) != nil ||
				d.Code != tc.code || !strings.Contains(d.Message, tc.message) {
				t.Fatalf("exit %d, stdout %q, stderr %q", status, out.String(), stderr.String())
			}
			if tc.code == "N3034" && (!strings.Contains(d.Hint, "--max-steps") || !strings.Contains(d.Hint, "10000000")) {
				t.Fatalf("missing step limit hint in %q", stderr.String())
			}
		})
	}
}

func TestUnresolvedImportDiagnostics(t *testing.T) {
	path := writeFixture(t, "pkg main\nimport lib\nfun Main() { lib.Do() }\n")
	root := filepath.Dir(path)
	if err := os.Mkdir(filepath.Join(root, "lib"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "deps", "empty"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "deps", "file"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	child := filepath.Join(root, "lib", "lib.nutria")
	for _, target := range []string{"missing", "empty", "file"} {
		t.Run(target, func(t *testing.T) {
			src := "pkg lib\nimport deps/" + target + " as x\nfun Do() { x.Bad() }\n"
			if err := os.WriteFile(child, []byte(src), 0600); err != nil {
				t.Fatal(err)
			}
			for _, args := range [][]string{{"--check"}, nil} {
				var out, stderr bytes.Buffer
				status := runCLI(append(args, "--diagnostic-format=json", path), &out, &stderr)
				var d wireDiagnostic
				if status != 1 || out.Len() != 0 || json.Unmarshal(stderr.Bytes(), &d) != nil ||
					d.Code != "N2012" || filepath.Base(d.File) != "lib.nutria" || d.Span == nil || (*d.Span)[0] != 2 {
					t.Fatalf("%v exit %d, stdout %q, stderr %q", args, status, out.String(), stderr.String())
				}
			}
		})
	}
}

func TestStepLimitInTestHasNoScriptFlagHint(t *testing.T) {
	path := writeFixture(t, "pkg main\ntest \"limit\" { for true {} }\n")
	var out, stderr bytes.Buffer
	status := runCLI([]string{"test", "--diagnostic-format=json", path}, &out, &stderr)
	var row struct{ Diagnostic wireDiagnostic }
	if status != 1 || stderr.Len() != 0 || json.Unmarshal(out.Bytes(), &row) != nil ||
		row.Diagnostic.Code != "N3034" || strings.Contains(row.Diagnostic.Hint, "--max-steps") {
		t.Fatalf("exit %d, stdout %q, stderr %q", status, out.String(), stderr.String())
	}
}

func TestStepLimitHints(t *testing.T) {
	path := writeFixture(t, "pkg main\nfun Main() { for true {} }\n")
	const raise = "Set --max-steps=N before the script path (maximum 10000000)."
	for _, tc := range []struct{ name, flag, hint string }{
		{"default", "", raise},
		{"below maximum", "--max-steps=9999999", raise},
		{"maximum", "--max-steps=10000000", "--max-steps is already at the maximum of 10000000."},
		{"fatal fixture", "--test-fixture", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			args := []string{"--diagnostic-format=json"}
			if tc.flag != "" {
				args = append(args, tc.flag)
			}
			var out, stderr bytes.Buffer
			status := runCLI(append(args, path), &out, &stderr)
			var d wireDiagnostic
			if status != 1 || out.Len() != 0 || json.Unmarshal(stderr.Bytes(), &d) != nil ||
				d.Code != token.StepLimit || d.Hint != tc.hint {
				t.Fatalf("exit %d, stdout %q, stderr %q, want hint %q", status, out.String(), stderr.String(), tc.hint)
			}
		})
	}
}

func TestPackageErrorsAreNotUnresolvedImports(t *testing.T) {
	verify := func(t *testing.T, path, message string) {
		t.Helper()
		for _, args := range [][]string{{"--check"}, nil} {
			var out, stderr bytes.Buffer
			status := runCLI(append(args, "--diagnostic-format=json", path), &out, &stderr)
			var d wireDiagnostic
			if status != 1 || out.Len() != 0 || json.Unmarshal(stderr.Bytes(), &d) != nil ||
				d.Code == token.UnresolvedImport || !strings.Contains(d.Message, message) {
				t.Fatalf("%v exit %d, stdout %q, stderr %q", args, status, out.String(), stderr.String())
			}
		}
	}
	const main = "pkg main\nimport lib\nfun Main() {}\n"
	t.Run("cycle", func(t *testing.T) {
		path := writeFixture(t, main)
		lib := filepath.Join(filepath.Dir(path), "lib")
		if err := os.Mkdir(lib, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(lib, "lib.nutria"), []byte("pkg lib\nimport lib\n"), 0600); err != nil {
			t.Fatal(err)
		}
		verify(t, path, "import cycle")
	})
	t.Run("escaping symlink", func(t *testing.T) {
		path := writeFixture(t, main)
		if err := os.Symlink(t.TempDir(), filepath.Join(filepath.Dir(path), "lib")); err != nil {
			t.Skipf("symlinks unavailable: %v", err)
		}
		verify(t, path, "escapes the program directory")
	})
	t.Run("unreadable entry directory", func(t *testing.T) {
		path := writeFixture(t, "pkg main\nfun Main() {}\n")
		root := filepath.Dir(path)
		// Allow lookup of the entry file but deny listing its directory.
		if err := os.Chmod(root, 0100); err != nil {
			t.Fatal(err)
		}
		defer os.Chmod(root, 0700)
		if _, err := os.ReadDir(root); err == nil {
			t.Skip("directory permissions are not enforced for this user")
		}
		verify(t, path, "cannot read package directory")
	})
}

// Verify that a structured diagnostic is rendered from its fields rather than
// flattening all its details into an unused error string.
type countingDiagnosticError struct {
	diagnostic *token.Diagnostic
	calls      int
}

func (e *countingDiagnosticError) Unwrap() error { return e.diagnostic }
func (e *countingDiagnosticError) Error() string {
	e.calls++
	return e.diagnostic.Error()
}

func TestWriteDiagnosticAvoidsFlatteningStructuredDetails(t *testing.T) {
	for _, format := range []string{"text", "json"} {
		t.Run(format, func(t *testing.T) {
			d := &token.Diagnostic{Code: token.TestAssertion, Message: "100 of 100 assertions failed", Details: make([]string, 100)}
			for i := range d.Details {
				d.Details[i] = strings.Repeat("mismatch ", 40)
			}
			wrapped := &countingDiagnosticError{diagnostic: d}
			var got, want bytes.Buffer
			writeDiagnostic(&got, wrapped, format, false)
			writeDiagnostic(&want, d, format, false)
			if wrapped.calls != 0 || got.String() != want.String() {
				t.Fatalf("Error() called %d times; output equal: %t", wrapped.calls, got.String() == want.String())
			}
		})
	}
}
