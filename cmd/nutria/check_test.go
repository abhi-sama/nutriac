package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCheckCLI(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "main.nutria")
	compile := func(program string) (string, string, int) {
		t.Helper()
		if err := os.WriteFile(path, []byte(program), 0600); err != nil {
			t.Fatal(err)
		}
		var out, stderr bytes.Buffer
		code := runCLI([]string{"--check", "--diagnostic-format=json", path}, &out, &stderr)
		return out.String(), stderr.String(), code
	}
	out, stderr, code := compile("pkg main\nimport io/text\nfun Main(){ Println(text.Load(\"absent.txt\")); Println(1 / 0) }")
	if code != 0 || out != "" || stderr != "" {
		t.Fatalf("no-execution check returned %d, %q %q", code, out, stderr)
	}
	out, stderr, code = compile("pkg main\nfun Main(){ Println(missing); Println(another) }")
	if code != 1 || out != "" {
		t.Fatalf("diagnostic check returned %d, %q %q", code, out, stderr)
	}
	lines := strings.Split(strings.TrimSpace(stderr), "\n")
	if len(lines) != 2 {
		t.Fatalf("wanted exactly two JSON lines, got %q", stderr)
	}
	for _, line := range lines {
		var d struct {
			Code string
			Span [4]int
		}
		if err := json.Unmarshal([]byte(line), &d); err != nil || d.Code != "N2001" || d.Span[0] != 2 {
			t.Fatalf("invalid diagnostic: %q (%v)", line, err)
		}
	}
}

func TestCheckRegexCLI(t *testing.T) {
	path := filepath.Join(t.TempDir(), "main.nutria")
	program := "pkg main\nimport regex\nfun Main() { Println(\"should not run\"); regex.Compile(\"[\") }\n"
	if err := os.WriteFile(path, []byte(program), 0600); err != nil {
		t.Fatal(err)
	}
	var out, stderr bytes.Buffer
	code := runCLI([]string{"--check", "--diagnostic-format=json", path}, &out, &stderr)
	var d struct {
		Code string
		Span [4]int
	}
	literalCol := strings.Index(strings.Split(program, "\n")[2], "\"[\"") + 1
	if err := json.Unmarshal(stderr.Bytes(), &d); code != 1 || out.Len() != 0 || err != nil ||
		d.Code != "N3009" || d.Span != ([4]int{3, literalCol, 3, literalCol + 3}) {
		t.Fatalf("wanted a single literal diagnostic without execution, got %d, %q, %q", code, out.String(), stderr.String())
	}
}

func TestArgumentCountDiagnosticMatchesCheckAndRun(t *testing.T) {
	const program = "pkg main\nfun Sum(a, b) { ret a + b }\nfun Main() { Sum(1) }\n"
	path := writeFixture(t, program)
	var diagnostics []string
	for _, mode := range []string{"check", "run"} {
		args := []string{"--diagnostic-format=json", path}
		if mode == "check" {
			args = append([]string{"--check"}, args...)
		}
		var out, stderr bytes.Buffer
		rc := runCLI(args, &out, &stderr)
		var d wireDiagnostic
		if rc != 1 || out.Len() != 0 || json.Unmarshal(stderr.Bytes(), &d) != nil ||
			d.Code != "N3025" || d.Span == nil || *d.Span != ([4]int32{3, 17, 3, 18}) {
			t.Fatalf("%s: status %d, output %q, error %q", mode, rc, &out, &stderr)
		}
		diagnostics = append(diagnostics, stderr.String())
	}
	if diagnostics[0] != diagnostics[1] {
		t.Fatalf("checker and runtime disagree: %#v", diagnostics)
	}
}

// Canonical and legacy invocations share one diagnostic/execution-free path.
func TestCheckCommandParity(t *testing.T) {
	valid := writeFixture(t, `pkg main
import io/text
fun Main(){ Println("must not execute"); Println(text.Load("missing.txt")) }
test "not run" { Println(1/0) }
`)
	invalid := writeFixture(t, "pkg main\nfun Main(){ Println(missing) }\n")
	invalidTest := writeFixture(t, "pkg main\nfun Main() {}\ntest \"t\" { Println(missing) }\n")
	policy := filepath.Join(t.TempDir(), "policy.json")
	if err := os.WriteFile(policy, []byte(`{"version":1,"fs":{"create":["out.txt"]}}`), 0600); err != nil {
		t.Fatal(err)
	}
	badPolicy := filepath.Join(t.TempDir(), "bad.json")
	if err := os.WriteFile(badPolicy, []byte(`{"version":2}`), 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		args []string
		code int
	}{
		{"valid", []string{valid}, 0},
		{"valid tests", []string{"--tests", valid}, 0},
		{"invalid text", []string{invalid}, 1},
		{"invalid JSON", []string{"--diagnostic-format=json", invalid}, 1},
		{"skip test body", []string{invalidTest}, 0},
		{"explicitly skip test body", []string{"--tests=false", invalidTest}, 0},
		{"check test body", []string{"--tests", "--diagnostic-format=json", invalidTest}, 1},
		{"valid policy", []string{"--capabilities=" + policy, valid}, 0},
		{"caps alias", []string{"--caps=" + policy, valid}, 0},
		{"invalid policy", []string{"--diagnostic-format=json", "--caps=" + badPolicy, valid}, 2},
		{"grants forbidden", []string{"--allow-create=out.txt", valid}, 2},
		{"max steps forbidden", []string{"--max-steps=10", valid}, 2},
		{"color parity", []string{"--color=always", invalid}, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			run := func(mode string) (int, string, string) {
				var out, diag bytes.Buffer
				code := runCLI(append([]string{mode}, tc.args...), &out, &diag)
				return code, out.String(), diag.String()
			}
			ac, ao, ad := run("check")
			bc, bo, bd := run("--check")
			if ac != tc.code || ac != bc || ao != "" || ao != bo || ad != bd {
				t.Fatalf("check=(%d,%q,%q) legacy=(%d,%q,%q)", ac, ao, ad, bc, bo, bd)
			}
			if _, err := os.Stat(filepath.Join(filepath.Dir(valid), "out.txt")); !os.IsNotExist(err) {
				t.Fatalf("check created output: %v", err)
			}
		})
	}
}

func TestCheckCommandRejectsExecution(t *testing.T) {
	path := writeFixture(t, "pkg main\nfun Main(){ Println(\"must never execute\") }\n")
	for _, args := range [][]string{
		{"check"}, {"check", path, path}, {"check", path, "--tests"},
		{"check", "--check=false", path},
		{"check", "--repl", path},
		{"check", "--test-fixture", path},
		{"check", "--experimental-vm", path},
		{"check", "--allow-net=example.com", path},
		{"check", "--allow-read=in.txt", path},
		{"check", "--allow-create=out.txt", path},
		{"check", "--allow-env=HOME", path},
		{"check", "--allow-clock", path},
		{"check", "--max-steps=100", path},
		{"check", "--unknown", path},
	} {
		var out, diag bytes.Buffer
		if code := runCLI(args, &out, &diag); code != 2 || out.Len() != 0 || diag.Len() == 0 {
			t.Fatalf("%v: exit %d out %q diag %q", args, code, &out, &diag)
		}
	}
	var out, diag bytes.Buffer
	if code := runCLI([]string{"check"}, &out, &diag); code != 2 || !strings.Contains(diag.String(), "nutria check --help") {
		t.Fatalf("command usage: %d %q", code, &diag)
	}
	// Checking a script named check.nutria is still ordinary path dispatch.
	script := filepath.Join(t.TempDir(), "check.nutria")
	if err := os.WriteFile(script, []byte("pkg main\nfun Main(){ Println(\"run\") }\n"), 0600); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	diag.Reset()
	for _, args := range [][]string{{script}, {"--check=false", script}} {
		out.Reset()
		diag.Reset()
		if code := runCLI(args, &out, &diag); code != 0 || out.String() != "run\n" || diag.Len() != 0 {
			t.Fatalf("script execution changed: %d %q %q", code, &out, &diag)
		}
	}
}
