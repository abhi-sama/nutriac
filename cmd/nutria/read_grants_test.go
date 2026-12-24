//go:build linux || darwin

package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nutria-lang/nutriac/compiler"
	"github.com/nutria-lang/nutriac/token"
	"golang.org/x/sys/unix"
)

func TestNativeReadGrants(t *testing.T) {
	dir := t.TempDir()
	put := func(name, contents string) string {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(contents), 0600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	put("reports/a.json", "{}")
	put("reports/b.json", "{}")
	put("reports/subdir/one.txt", "line\n")
	put("nested/one.txt", "line\n")
	if err := os.Symlink("reports/a.json", filepath.Join(dir, "linked.json")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("reports", filepath.Join(dir, "linked")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("no-file.json", filepath.Join(dir, "dangling.json")); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, body, wanted string
		flags              []string
		denied             bool
	}{
		{name: "no grant", body: `json.TryLoad("reports/a.json")`, denied: true},
		{name: "ungranted missing", body: `json.TryLoad("absent.json")`, denied: true},
		{name: "does not grant siblings", body: `json.Load("reports/b.json")`, flags: []string{"--allow-read=reports/a.json"}, denied: true},
		{name: "two exact files", body: `Println(Len(json.Load("reports/a.json")), text.Load("nested/one.txt"))`, flags: []string{"--allow-read=reports/a.json", "--allow-read=nested/one.txt"}, wanted: "0 line\n\n"},
		{name: "granted absent is recoverable", body: `match json.TryLoad("absent.json") { ok(value) { Println("unexpected") } err(code, _) { Println(code) } }`, flags: []string{"--allow-read=absent.json"}, wanted: "not_found\n"},
		{name: "text stream checks at construction", body: `let lines = text.Lines("nested/one.txt")`, denied: true},
		{name: "try stream checks at construction", body: `let lines = text.TryLines("nested/one.txt")`, denied: true},
		{name: "granted stream can iterate", body: `for line := text.Lines("nested/one.txt") { Println(line) }`, flags: []string{"--allow-read=nested/one.txt"}, wanted: "line\n"},
		{name: "linked final path rejected", body: `json.TryLoad("linked.json")`, flags: []string{"--allow-read=linked.json", "--allow-read=reports/a.json"}, denied: true},
		{name: "linked parent rejected", body: `json.Load("linked/a.json")`, flags: []string{"--allow-read=linked/a.json"}, denied: true},
		{name: "directory through linked parent rejected at read", body: `json.TryLoad("linked/subdir")`, flags: []string{"--allow-read=linked/subdir"}, denied: true},
		{name: "link to directory rejected at read", body: `json.TryLoad("linked")`, flags: []string{"--allow-read=linked"}, denied: true},
		{name: "dangling link is not missing", body: `json.TryLoad("dangling.json")`, flags: []string{"--allow-read=dangling.json"}, denied: true},
		{name: "fixture mode has no implicit grants", body: `text.Load("nested/one.txt")`, flags: []string{"--test-fixture"}, denied: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			entry := put("main.nutria", "pkg main\nimport (enc/json, io/text)\nfun Main() {\n"+tc.body+"\n}\n")
			args := append([]string{"--diagnostic-format=json"}, tc.flags...)
			args = append(args, entry)
			var out, diag bytes.Buffer
			rc := runCLI(args, &out, &diag)
			if !tc.denied {
				if rc != 0 || out.String() != tc.wanted || diag.Len() != 0 {
					t.Fatalf("rc=%d, stdout=%q, stderr=%q", rc, &out, &diag)
				}
				return
			}
			var d wireDiagnostic
			if rc != 1 || out.Len() != 0 || json.Unmarshal(diag.Bytes(), &d) != nil || d.Code != "N3024" || d.Span == nil || d.Span[0] != 4 {
				t.Fatalf("want fatal diagnostic at call, rc=%d, stdout=%q, stderr=%q", rc, &out, &diag)
			}
		})
	}
}

func TestDirectoryReadGrants(t *testing.T) {
	entry := writeFixture(t, `pkg main
import io/text
fun Main() {
    Println("script started")
    Println(text.Load("data/a.txt"))
}
`)
	root := filepath.Dir(entry)
	makeDir := func(name string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Join(root, name), 0700); err != nil {
			t.Fatal(err)
		}
	}
	put := func(path, data string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	makeDir("data/nested")
	put(filepath.Join(root, "data/a.txt"), "hello")
	policy := filepath.Join(t.TempDir(), "policy.json")
	put(policy, `{"version":1,"fs":{"read":["data/a.txt","data"]}}`)
	alias := filepath.Join(filepath.Dir(policy), "script-dir")
	if err := os.Symlink(root, alias); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, grant, file string
		args              []string
	}{
		{"flag", "data", "", []string{"--allow-read=data", entry}},
		{"mixed and nested flags", "data/nested", "", []string{"--allow-read=data/a.txt", "--allow-read=data/nested", entry}},
		{"policy", "data", policy, []string{"--capabilities=" + policy, entry}},
		{"alias", "data", policy, []string{"--caps=" + policy, entry}},
		{"check with policy", "data", policy, []string{"--check", "--capabilities=" + policy, entry}},
		{"check with alias and symlinked script parent", "data", policy, []string{"--check", "--caps=" + policy, filepath.Join(alias, filepath.Base(entry))}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, format := range []string{"text", "json"} {
				var out, stderr bytes.Buffer
				args := append([]string{"--diagnostic-format=" + format}, tc.args...)
				if rc := runCLI(args, &out, &stderr); rc != 2 || out.Len() != 0 {
					t.Fatalf("%s: exit %d, stdout %q, stderr %q", format, rc, &out, &stderr)
				}
				if format == "text" {
					if !strings.Contains(stderr.String(), "error[N2010]") || !strings.Contains(stderr.String(), "exact file") || !strings.Contains(stderr.String(), `"`+tc.grant+`"`) {
						t.Fatalf("unexpected diagnostic: %q", &stderr)
					}
					continue
				}
				var d wireDiagnostic
				if err := json.Unmarshal(stderr.Bytes(), &d); err != nil || d.Code != token.InvalidCapabilities || d.File != tc.file || d.Span != nil ||
					!strings.Contains(d.Message, "exact file") || !strings.Contains(d.Message, `"`+tc.grant+`"`) || !strings.Contains(d.Message, "directory") {
					t.Fatalf("unexpected diagnostic: %q", &stderr)
				}
			}
		})
	}
	t.Run("native compiler API", func(t *testing.T) {
		var out bytes.Buffer
		err := compiler.RunWithOptions(entry, &out, compiler.RunOptions{AllowRead: []string{"data"}})
		var d *token.Diagnostic
		if !errors.As(err, &d) || d.Code != token.InvalidCapabilities || out.Len() != 0 {
			t.Fatalf("stdout %q, error %v", &out, err)
		}
	})
}

func TestReadGrantPreflightPreservesFileBehavior(t *testing.T) {
	entry := writeFixture(t, `pkg main
import (io/text, os/cli)
fun Main() {
    match text.TryLoad(cli.Args()[0]) {
        ok(contents) { Println(contents) }
        err(code, _) { Println(code) }
    }
}
`)
	dir := filepath.Dir(entry)
	if err := os.WriteFile(filepath.Join(dir, "file.txt"), []byte("contents"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := unix.Mkfifo(filepath.Join(dir, "pipe"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "locked"), 0); err != nil {
		t.Fatal(err)
	}
	policy := filepath.Join(t.TempDir(), "policy.json")
	for _, tc := range []struct{ path, want string }{
		{"file.txt", "contents\n"},
		{"absent.txt", "not_found\n"},
		{"pipe", "io_error\n"},
		{"locked/child", "io_error\n"},
	} {
		t.Run(tc.path, func(t *testing.T) {
			if tc.path == "locked/child" && os.Geteuid() == 0 {
				t.Skip("root bypasses directory permissions")
			}
			if err := os.WriteFile(policy, []byte(`{"version":1,"fs":{"read":["`+tc.path+`"]}}`), 0600); err != nil {
				t.Fatal(err)
			}
			for _, flag := range []string{"--allow-read=" + tc.path, "--capabilities=" + policy} {
				var out, stderr bytes.Buffer
				if rc := runCLI([]string{flag, entry, tc.path}, &out, &stderr); rc != 0 || out.String() != tc.want || stderr.Len() != 0 {
					t.Fatalf("%s: exit %d, stdout %q, stderr %q", flag, rc, &out, &stderr)
				}
			}
		})
	}
}

func TestReadGrantPreflightClosesDescriptors(t *testing.T) {
	entry := writeFixture(t, "pkg main\nfun Main() {}\n")
	if err := os.Mkdir(filepath.Join(filepath.Dir(entry), "data"), 0700); err != nil {
		t.Fatal(err)
	}
	openFiles := func() int {
		t.Helper()
		entries, err := os.ReadDir("/dev/fd")
		if err != nil {
			t.Skipf("cannot count open descriptors: %v", err)
		}
		return len(entries)
	}
	// Many grants make a leak stand out from descriptors the Go runtime opens.
	grants := make([]string, 100)
	for i := range grants {
		grants[i] = "data/absent.txt"
	}
	before := openFiles()
	if err := compiler.RunWithOptions(entry, io.Discard, compiler.RunOptions{AllowRead: grants}); err != nil {
		t.Fatal(err)
	}
	if after := openFiles(); after-before >= len(grants)/2 {
		t.Fatalf("open descriptors grew from %d to %d", before, after)
	}
}

func TestReadGrantFlagValidation(t *testing.T) {
	for _, args := range [][]string{
		{"--allow-read=../x", "main.nutria"},
		{"--allow-read=./x", "main.nutria"},
		{"--allow-read=/x", "main.nutria"},
		{"--allow-read=x//y", "main.nutria"},
		{"--allow-read=x/", "main.nutria"},
		{"--allow-read=.", "main.nutria"},
		{"--allow-read=", "main.nutria"},
		{"--allow-read=x", "--check", "main.nutria"},
		{"--allow-read=x", "--repl"},
	} {
		var out, diag bytes.Buffer
		if rc := runCLI(args, &out, &diag); rc != 2 || out.Len() != 0 || !strings.Contains(diag.String(), "--allow-read") {
			t.Errorf("%q: rc=%d stdout=%q stderr=%q", args, rc, &out, &diag)
		}
	}
}
