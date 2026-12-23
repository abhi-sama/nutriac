package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const recursiveFmtRaw = "pkg main\nrec Options {a,b,c,d}\n"
const recursiveFmtExpected = "pkg main\nrecord Options {\n    a,\n    b,\n    c,\n    d\n}\n"

func writeTreeFixture(t *testing.T, root, relative, source string, mode os.FileMode) string {
	t.Helper()
	path := filepath.Join(root, relative)
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(source), mode); err != nil {
		t.Fatal(err)
	}
	return path
}

func expectTreeFile(t *testing.T, path, want string) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil || string(got) != want {
		t.Fatalf("%s: got %q, %v; want %q", path, got, err, want)
	}
}

func runFormatTreeCLI(args ...string) (int, string, string) {
	var out, diag bytes.Buffer
	code := runCLI(append([]string{"fmt"}, args...), &out, &diag)
	return code, out.String(), diag.String()
}

func TestRecursiveFormatPreviewAndWrite(t *testing.T) {
	root := t.TempDir()
	a := writeTreeFixture(t, root, "a file.nutria", recursiveFmtRaw, 0640)
	nested := writeTreeFixture(t, root, "nested/code.nutria", recursiveFmtRaw, 0600)
	already := writeTreeFixture(t, root, "stable.nutria", recursiveFmtExpected, 0600)
	skip := []string{
		writeTreeFixture(t, root, ".hidden/nothing.nutria", recursiveFmtRaw, 0600),
		writeTreeFixture(t, root, ".git/nothing.nutria", recursiveFmtRaw, 0600),
		writeTreeFixture(t, root, ".ignored.nutria", recursiveFmtRaw, 0600),
		writeTreeFixture(t, root, "legacy.nu", recursiveFmtRaw, 0600),
	}
	outside := writeTreeFixture(t, t.TempDir(), "outside.nutria", recursiveFmtRaw, 0600)
	skip = append(skip, outside)
	if err := os.Symlink(outside, filepath.Join(root, "linked.nutria")); err == nil {
		if err := os.Symlink(filepath.Dir(outside), filepath.Join(root, "linked-dir")); err != nil {
			t.Fatal(err)
		}
	}
	before, err := os.Stat(already)
	if err != nil {
		t.Fatal(err)
	}
	code, out, diag := runFormatTreeCLI("--recursive", root)
	if code != 0 || diag != "" || out != "\"a file.nutria\"\n\"nested/code.nutria\"\n" {
		t.Fatalf("preview: %d, %q, %q", code, out, diag)
	}
	expectTreeFile(t, a, recursiveFmtRaw)
	expectTreeFile(t, nested, recursiveFmtRaw)

	code, out, diag = runFormatTreeCLI("--recursive", "--write", root)
	if code != 0 || out != "" || diag != "" {
		t.Fatalf("write: %d, %q, %q", code, out, diag)
	}
	expectTreeFile(t, a, recursiveFmtExpected)
	expectTreeFile(t, nested, recursiveFmtExpected)
	stat, err := os.Stat(a)
	if err != nil || stat.Mode().Perm() != 0640 {
		t.Fatalf("mode not preserved: %v, %v", stat, err)
	}
	stat, err = os.Stat(already)
	if err != nil || !os.SameFile(before, stat) {
		t.Fatalf("unchanged file was replaced: %v", err)
	}
	for _, path := range skip {
		expectTreeFile(t, path, recursiveFmtRaw)
	}
	code, out, diag = runFormatTreeCLI("--recursive", root)
	if code != 0 || out != "" || diag != "" {
		t.Fatalf("second preview: %d, %q, %q", code, out, diag)
	}
}

func TestRecursiveFormatValidatesBeforeWriting(t *testing.T) {
	for _, tc := range []struct {
		name, source, want string
		mode               os.FileMode
	}{
		{"invalid syntax", "pkg main\nfun Main(\n", "expected", 0600},
		{"read-only change", recursiveFmtRaw, "read-only", 0400},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			first := writeTreeFixture(t, root, "a.nutria", recursiveFmtRaw, 0600)
			bad := writeTreeFixture(t, root, "z/bad.nutria", tc.source, tc.mode)
			code, out, diag := runFormatTreeCLI("--recursive", "--write", "--diagnostic-format=json", root)
			var d wireDiagnostic
			if code != 1 || out != "" || json.Unmarshal([]byte(diag), &d) != nil || d.File != bad || !strings.Contains(d.Message, tc.want) {
				t.Fatalf("write: %d, %q, %q", code, out, diag)
			}
			expectTreeFile(t, first, recursiveFmtRaw)
			expectTreeFile(t, bad, tc.source)
		})
	}
}

func TestRecursiveFormatRequiresDirectory(t *testing.T) {
	root := t.TempDir()
	file := writeTreeFixture(t, root, "main.nutria", recursiveFmtRaw, 0600)
	targets := []string{file}
	if link := filepath.Join(root, "dir-link"); os.Symlink(root, link) == nil {
		targets = append(targets, link+string(os.PathSeparator))
	}
	for _, path := range targets {
		code, out, diag := runFormatTreeCLI("--recursive", path)
		if code != 1 || out != "" || !strings.Contains(diag, "requires a directory") {
			t.Fatalf("%s: %d, %q, %q", path, code, out, diag)
		}
	}
}
