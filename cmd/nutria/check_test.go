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
