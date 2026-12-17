package main

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestNutriaTestCLI(t *testing.T) {
	dir := t.TempDir()
	binary := filepath.Join(dir, "nutria")
	build := exec.Command("go", "build", "-o", binary, ".")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build test CLI: %v\n%s", err, out)
	}
	root, err := filepath.Abs("../../examples/testing")
	if err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) (string, string, int) {
		cmd := exec.Command(binary, args...)
		var out, diag bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &diag
		if err := cmd.Run(); err != nil {
			if e, ok := err.(*exec.ExitError); ok {
				return out.String(), diag.String(), e.ExitCode()
			}
			t.Fatal(err)
		}
		return out.String(), diag.String(), 0
	}
	t.Run("ordinary invocation never runs test blocks", func(t *testing.T) {
		out, diag, code := run(filepath.Join(root, "main.nutria"))
		if code != 0 || diag != "" || out != "Run nutria test to execute the examples.\n" {
			t.Fatalf("status=%d out=%q diag=%q", code, out, diag)
		}
	})
	t.Run("runs all cases and preserves original report", func(t *testing.T) {
		path := filepath.Join(root, "fatal", "report", "report.json")
		before, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		out, diag, code := run("test", filepath.Join(root, "main.nutria"))
		if code != 0 || diag != "" || !strings.Contains(out, "5 passed, 0 failed") {
			t.Fatalf("status=%d out=%q diag=%q", code, out, diag)
		}
		after, err := os.ReadFile(path)
		if err != nil || !bytes.Equal(before, after) {
			t.Fatalf("source fixture changed: %v", err)
		}
	})
	t.Run("every example package runs its Nutria tests", func(t *testing.T) {
		entries, err := filepath.Glob(filepath.Join(filepath.Dir(root), "*", "main.nutria"))
		if err != nil || len(entries) == 0 {
			t.Fatalf("no example packages: %v", err)
		}
		for _, entry := range entries {
			t.Run(filepath.Base(filepath.Dir(entry)), func(t *testing.T) {
				out, diag, code := run("test", entry)
				if code != 0 || diag != "" {
					t.Fatalf("status=%d out=%q diag=%q", code, out, diag)
				}
			})
		}
	})
	t.Run("isolated test can replay by name in JSON mode", func(t *testing.T) {
		out, diag, code := run("test", "--diagnostic-format=json", "--match", "uses only declared fixtures", filepath.Join(root, "main.nutria"))
		var row map[string]any
		if code != 0 || diag != "" || json.Unmarshal([]byte(out), &row) != nil || row["status"] != "pass" || row["test"] != "uses only declared fixtures" {
			t.Fatalf("status=%d out=%q diag=%q", code, out, diag)
		}
	})
	t.Run("assertion mismatches produce actionable diagnostics", func(t *testing.T) {
		d := t.TempDir()
		path := filepath.Join(d, "main.nutria")
		data := "pkg main\nimport (core/test, math)\ntest \"wrong\" {\n    test.ExpectError(math.TryAbs(4), \"out_of_range\")\n}\n"
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		out, diag, code := run("test", "--diagnostic-format=json", path)
		if code != 1 || diag != "" || !strings.Contains(out, "N5001") || !strings.Contains(out, "got success") || !strings.Contains(out, "[4,") {
			t.Fatalf("status=%d out=%q diag=%q", code, out, diag)
		}
	})
	t.Run("same code at a different line is not a pass", func(t *testing.T) {
		d := t.TempDir()
		write := func(path, body string) {
			if err := os.WriteFile(filepath.Join(d, path), []byte(body), 0600); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.Mkdir(filepath.Join(d, "fatal"), 0700); err != nil {
			t.Fatal(err)
		}
		write("main.nutria", "pkg main\nfun Main() {}\n")
		write(suiteManifest, "{\"fatal\":[{\"name\":\"wrong line\",\"entry\":\"fatal/main.nutria\"}]}")
		write("fatal/main.nutria", "pkg main\nfun check(n: Int) { ret n }\nfun Main() {\n    check(\"bad\")\n    check(\"also bad\") // want-error N3001\n}\n")
		out, diag, code := run("test", filepath.Join(d, "main.nutria"))
		if code != 1 || !strings.Contains(diag, "expected N3001 at main.nutria:5, got N3001 at main.nutria:") || strings.Contains(out, "1 passed") {
			t.Fatalf("status=%d out=%q diag=%q", code, out, diag)
		}
	})
	t.Run("fatal fixture cannot leave the suite", func(t *testing.T) {
		d := t.TempDir()
		path := filepath.Join(d, "main.nutria")
		if err := os.WriteFile(path, []byte("pkg main\n"), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(d, suiteManifest), []byte("{\"fatal\":[{\"name\":\"outside\",\"entry\":\"../main.nutria\"}]}"), 0600); err != nil {
			t.Fatal(err)
		}
		_, diag, code := run("test", path)
		if code != 2 || !strings.Contains(diag, "invalid fatal fixture entry") {
			t.Fatalf("status=%d diag=%q", code, diag)
		}
	})
}

func TestNutriaRejectsValueReturnsInTests(t *testing.T) {
	for _, tc := range []struct {
		name      string
		imports   string
		header    string
		statement string
		column    int32
		property  bool
	}{
		{"ordinary false", "", "test \"bad\" {", "    ret false", 5, false},
		{"ordinary result", "import strconv\n", "test \"bad\" {", "    ret strconv.TryParseInt(\"oops\")", 5, false},
		{"ordinary null", "", "test \"bad\" {", "    ret null", 5, false},
		{"property result", "import strconv\n", "test \"bad\"(n: Int) {", "    if n > 0 { ret strconv.TryParseInt(\"oops\") }", 16, true},
		{"unreached branch", "", "test \"bad\"(n: Int) {", "    if false { ret true }", 16, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			program := "pkg main\n" + tc.imports + tc.header + "\n" + tc.statement + "\n}\n"
			path := writeFixture(t, program)
			line := int32(3 + strings.Count(tc.imports, "\n"))
			wantSpan := [4]int32{line, tc.column, line, tc.column + 3}
			verify := func(exit int, args ...string) {
				t.Helper()
				var out, stderr bytes.Buffer
				code := runCLI(append(args, path), &out, &stderr)
				var d wireDiagnostic
				if code != exit || out.Len() != 0 || json.Unmarshal(stderr.Bytes(), &d) != nil ||
					d.Code != "N2007" || d.Span == nil || *d.Span != wantSpan {
					t.Fatalf("%v: status=%d out=%q diag=%q", args, code, &out, &stderr)
				}
			}
			verify(1, "--check", "--diagnostic-format=json")
			verify(2, "test", "--diagnostic-format=json")
			if tc.property {
				verify(2, "test", "--diagnostic-format=json", "--match", "bad", "--replay=1")
			}
		})
	}
}

func TestNutriaTestAllowsBareReturnAndValueReturningHelpers(t *testing.T) {
	path := writeFixture(t, `pkg main
import core/test
fun answer() { ret 42 }
test "early exit" {
    let helper = fun() { ret answer() }
    test.Equal(helper(), 42)
    if true { ret }
    test.Equal(false, true)
}
test "property"(n: Int) {
    let helper = fun(x) { ret x }
    test.Equal(helper(n), n)
    ret
}
`)
	var out, stderr bytes.Buffer
	code := runCLI([]string{"test", path}, &out, &stderr)
	if code != 0 || stderr.Len() != 0 || !strings.Contains(out.String(), "2 passed, 0 failed") {
		t.Fatalf("status=%d out=%q diag=%q", code, &out, &stderr)
	}
}
