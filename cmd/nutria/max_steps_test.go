package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMaxStepsSharesBudgetAcrossImports(t *testing.T) {
	dir := t.TempDir()
	helper := filepath.Join(dir, "work")
	if err := os.Mkdir(helper, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(helper, "work.nutria"), []byte(`pkg work

fun Batch() {
    for _ := 1..600000 {}
}
`), 0600); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "main.nutria")
	if err := os.WriteFile(path, []byte(`pkg main
import work

fun Main() {
    work.Batch()
    work.Batch()
    Println("done")
}
`), 0600); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct{ name, flag, limit string }{
		{"default", "", "1000000"},
		{"minimum", "--max-steps=1", "1"},
		{"raised", "--max-steps=3000000", ""},
		{"maximum", "--max-steps=10000000", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			argv := []string{path}
			if tc.flag != "" {
				argv = append([]string{tc.flag}, argv...)
			}
			var stdout, stderr bytes.Buffer
			result := runCLI(argv, &stdout, &stderr)
			if tc.limit == "" {
				if result != 0 || stdout.String() != "done\n" || stderr.Len() != 0 {
					t.Fatalf("exit=%d, stdout=%q, stderr=%q", result, stdout.String(), stderr.String())
				}
				return
			}
			if result != 1 || stdout.Len() != 0 || !strings.Contains(stderr.String(), "configured limit: "+tc.limit+")") ||
				!strings.Contains(stderr.String(), ".nutria:") || !strings.Contains(stderr.String(), "error[N3034]") ||
				!strings.Contains(stderr.String(), "hint:") || !strings.Contains(stderr.String(), "--max-steps") ||
				!strings.Contains(stderr.String(), "10000000") {
				t.Fatalf("exit=%d, stdout=%q, stderr=%q", result, stdout.String(), stderr.String())
			}
			if tc.name == "default" && !strings.Contains(stderr.String(), "work.nutria:4:") {
				t.Fatalf("expected diagnostic in imported work: %s", stderr.String())
			}
		})
	}
}

func TestMaxStepsRejectsInvalidValuesAndModes(t *testing.T) {
	const entry = "not-run.nutria"
	for _, argv := range [][]string{
		{"--max-steps=0", entry}, {"--max-steps=-1", entry},
		{"--max-steps=10000001", entry}, {"--max-steps=1000000000000000000000", entry},
		{"--max-steps=0x100", entry}, {"--max-steps=", entry},
		{"--max-steps=1", "--max-steps=2", entry}, {"--check", "--max-steps=1", entry},
		{"--repl", "--max-steps=1"}, {"--test-fixture", "--max-steps=1", entry},
		{"test", "--max-steps=1", entry}, {"fmt", "--max-steps=1", entry},
	} {
		var stdout, stderr bytes.Buffer
		if result := runCLI(argv, &stdout, &stderr); result != 2 || stdout.Len() != 0 || !strings.Contains(stderr.String(), "max-steps") {
			t.Errorf("%v: exit=%d, stdout=%q, stderr=%q", argv, result, stdout.String(), stderr.String())
		}
	}
}

func TestMaxStepsAfterEntryIsScriptArgument(t *testing.T) {
	path := filepath.Join(t.TempDir(), "main.nutria")
	if err := os.WriteFile(path, []byte(`pkg main
import os/cli
fun Main() { Println(cli.Args()[0]) }
`), 0600); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	if result := runCLI([]string{path, "--max-steps=1"}, &stdout, &stderr); result != 0 ||
		stdout.String() != "--max-steps=1\n" || stderr.Len() != 0 {
		t.Fatalf("exit=%d, stdout=%q, stderr=%q", result, stdout.String(), stderr.String())
	}
}
