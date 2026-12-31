//go:build darwin || linux

package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCreateGrantCLI(t *testing.T) {
	for _, policy := range []bool{false, true} {
		t.Run(map[bool]string{false: "flag", true: "policy"}[policy], func(t *testing.T) {
			path := writeFixture(t, `pkg main
import (io/text, core/result, os/cli)
fun Main() {
    let r = text.TryCreate(cli.Args()[0], "café🐾\n")
    if result.Ok(r) { Println("created") } else { Println(result.Code(r)) }
}
`)
			root := filepath.Dir(path)
			if err := os.Mkdir(filepath.Join(root, "sub"), 0700); err != nil {
				t.Fatal(err)
			}
			flags := []string{"--allow-create=sub/out.txt"}
			if policy {
				name := filepath.Join(root, "caps.json")
				if err := os.WriteFile(name, []byte(`{"version":1,"fs":{"create":["sub/out.txt"]}}`), 0600); err != nil {
					t.Fatal(err)
				}
				flags = []string{"--caps=" + name}
			}
			run := func(name string, expectedCode int, expectedOut, expectedDiag string) {
				t.Helper()
				var out, diag bytes.Buffer
				args := append([]string{"--diagnostic-format=json"}, flags...)
				args = append(args, path, name)
				status := runCLI(args, &out, &diag)
				if status != expectedCode || out.String() != expectedOut {
					t.Fatalf("%s status %d out %q diag %q", name, status, out.String(), diag.String())
				}
				if expectedDiag != "" {
					var d wireDiagnostic
					if json.Unmarshal(diag.Bytes(), &d) != nil || d.Code != "N3036" || !strings.Contains(d.Hint, expectedDiag) {
						t.Fatalf("diag %s", diag.String())
					}
				}
			}
			hint := "--allow-create=PATH"
			if policy {
				hint = "fs.create"
			}
			run("sub/sibling.txt", 1, "", hint)
			run("sub/out.txt", 0, "created\n", "")
			run("sub/out.txt", 0, "already_exists\n", "")
			got, err := os.ReadFile(filepath.Join(root, "sub/out.txt"))
			if err != nil || string(got) != "café🐾\n" {
				t.Fatalf("data %q err %v", got, err)
			}
			entries, err := os.ReadDir(filepath.Join(root, "sub"))
			if err != nil || len(entries) != 1 {
				t.Fatalf("entries %v err %v", entries, err)
			}
		})
	}
}

func TestCreateGrantRefusesSymlinksAndTraversal(t *testing.T) {
	path := writeFixture(t, `pkg main
import (io/text, os/cli)
fun Main() { let _ = text.TryCreate(cli.Args()[0], "new") }
`)
	root := filepath.Dir(path)
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(root, "link")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "absent"), filepath.Join(root, "dangling")); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		grant, name string
		status      int
	}{{"link/out", "link/out", 1}, {"dangling", "dangling", 1}, {"safe", "../outside", 1}, {"../outside", "../outside", 2}, {"safe", "./safe", 1}} {
		var out, diag bytes.Buffer
		status := runCLI([]string{"--diagnostic-format=json", "--allow-create=" + tc.grant, path, tc.name}, &out, &diag)
		if status != tc.status || out.Len() != 0 {
			t.Fatalf("%+v status=%d diag=%q", tc, status, diag.String())
		}
		if status == 1 {
			var d wireDiagnostic
			if json.Unmarshal(diag.Bytes(), &d) != nil || d.Code != "N3036" || d.Hint != "" {
				t.Fatalf("unsafe path must have fatal denial without grant hint: %s", diag.String())
			}
		}
	}
	entries, err := os.ReadDir(outside)
	if err != nil || len(entries) != 0 {
		t.Fatalf("outside entries %v err %v", entries, err)
	}
}

func TestCreateGrantAuthorityIsSeparate(t *testing.T) {
	path := writeFixture(t, `pkg main
import (io/text, core/result)
fun Main() {
    let r = text.TryCreate("out.txt", "")
    Println(result.Ok(r))
    Println(text.Load("out.txt"))
}
`)
	var out, diag bytes.Buffer
	if code := runCLI([]string{"--allow-create=out.txt", path}, &out, &diag); code != 1 || out.String() != "true\n" || !strings.Contains(diag.String(), "--allow-read") {
		t.Fatalf("code=%d out=%q diag=%q", code, out.String(), diag.String())
	}
	file := filepath.Join(filepath.Dir(path), "out.txt")
	contents, err := os.ReadFile(file)
	if err != nil || len(contents) != 0 {
		t.Fatalf("published file %q err %v", contents, err)
	}
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{path}, {"--allow-read=out.txt", path}, {"--allow-create=out.txt", "--check", path}, {"--allow-create=out.txt", "--test-fixture", path}} {
		out.Reset()
		diag.Reset()
		if code := runCLI(args, &out, &diag); code == 0 {
			t.Fatalf("unexpected success %v", args)
		}
		if _, err := os.Lstat(file); !os.IsNotExist(err) {
			t.Fatalf("unexpected file %v", err)
		}
	}
}

func TestCreateGrantPolicyValidation(t *testing.T) {
	p, err := parseCapabilities([]byte(`{"version":1,"fs":{"read":["in.txt"],"create":["out.txt"]}}`))
	if err != nil || len(p.read) != 1 || len(p.create) != 1 || p.create[0] != "out.txt" {
		t.Fatalf("%+v %v", p, err)
	}
	for _, s := range []string{`{"version":1,"fs":{"create":null}}`, `{"version":1,"fs":{"create":[null]}}`, `{"version":1,"fs":{"create":["x/../out"]}}`, `{"version":1,"fs":{"create":[],"cr\u0065ate":[]}}`} {
		if _, err := parseCapabilities([]byte(s)); err == nil {
			t.Fatalf("accepted %s", s)
		}
	}
}

func TestCreateGrantPolicyCheckNeverCreates(t *testing.T) {
	path := writeFixture(t, `pkg main
import io/text
fun Main() { let _ = text.TryCreate("out.txt", "x") }
`)
	root := filepath.Dir(path)
	caps := filepath.Join(root, "caps.json")
	if err := os.WriteFile(caps, []byte(`{"version":1,"fs":{"create":["out.txt"]}}`), 0600); err != nil {
		t.Fatal(err)
	}
	var out, diag bytes.Buffer
	if code := runCLI([]string{"--check", "--caps=" + caps, path}, &out, &diag); code != 0 {
		t.Fatalf("check code=%d diag=%q", code, diag.String())
	}
	if code := runCLI([]string{"--caps=" + caps, "--allow-create=out.txt", path}, &out, &diag); code != 2 || !strings.Contains(diag.String(), "cannot be combined") {
		t.Fatalf("mixed code=%d diag=%q", code, diag.String())
	}
	if _, err := os.Lstat(filepath.Join(root, "out.txt")); !os.IsNotExist(err) {
		t.Fatalf("unexpected create: %v", err)
	}
}
