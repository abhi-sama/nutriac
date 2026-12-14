//go:build linux || darwin

package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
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
		{name: "does not grant subtrees", body: `json.Load("reports/a.json")`, flags: []string{"--allow-read=reports"}, denied: true},
		{name: "two exact files", body: `Println(Len(json.Load("reports/a.json")), text.Load("nested/one.txt"))`, flags: []string{"--allow-read=reports/a.json", "--allow-read=nested/one.txt"}, wanted: "0 line\n\n"},
		{name: "granted absent is recoverable", body: `match json.TryLoad("absent.json") { ok(value) { Println("unexpected") } err(code, _) { Println(code) } }`, flags: []string{"--allow-read=absent.json"}, wanted: "not_found\n"},
		{name: "text stream checks at construction", body: `let lines = text.Lines("nested/one.txt")`, denied: true},
		{name: "try stream checks at construction", body: `let lines = text.TryLines("nested/one.txt")`, denied: true},
		{name: "granted stream can iterate", body: `for line := text.Lines("nested/one.txt") { Println(line) }`, flags: []string{"--allow-read=nested/one.txt"}, wanted: "line\n"},
		{name: "linked final path rejected", body: `json.TryLoad("linked.json")`, flags: []string{"--allow-read=linked.json", "--allow-read=reports/a.json"}, denied: true},
		{name: "linked parent rejected", body: `json.Load("linked/a.json")`, flags: []string{"--allow-read=linked/a.json"}, denied: true},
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
			if rc != 1 || out.Len() != 0 || json.Unmarshal(diag.Bytes(), &d) != nil || d.Code != "N3024" || d.Span[0] != 4 {
				t.Fatalf("want fatal diagnostic at call, rc=%d, stdout=%q, stderr=%q", rc, &out, &diag)
			}
		})
	}
}

func TestReadGrantFlagValidation(t *testing.T) {
	for _, args := range [][]string{
		{"--allow-read=../x", "main.nutria"},
		{"--allow-read=./x", "main.nutria"},
		{"--allow-read=/x", "main.nutria"},
		{"--allow-read=x//y", "main.nutria"},
		{"--allow-read=x/", "main.nutria"},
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
