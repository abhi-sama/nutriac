package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/nutria-lang/nutriac/token"
)

func TestParseCapabilities(t *testing.T) {
	good := `{"version":1,"fs":{"read":["inputs/a.json","emoji-\uD83D\uDC3E.txt","replacement-\uFFFD.txt"]},"net":{"https":[{"host":"api.example.com","methods":["GET"]}]},"env":{"read":["CI"]}}`
	got, err := parseCapabilities([]byte(good))
	want := cliCapabilities{read: []string{"inputs/a.json", "emoji-🐾.txt", "replacement-�.txt"}, env: []string{"CI"}, httpsGet: []string{"api.example.com"}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("policy=%+v error=%v; want %+v", got, err, want)
	}
	for _, empty := range []string{`{"version":1}`, `{"version":1,"fs":{"read":[]},"net":{"https":[]},"env":{}}`} {
		p, err := parseCapabilities([]byte(empty))
		if err != nil || len(p.read)+len(p.env)+len(p.httpsGet) != 0 {
			t.Fatalf("empty policy granted access: %+v, %v", p, err)
		}
	}
	for _, tc := range []struct{ src, diagnostic string }{
		{`{}`, "version"},
		{`{"version":2}`, "version"},
		{`{"version":1.0}`, "version"},
		{`{"version":1,"v\u0065rsion":1}`, "duplicate key"},
		{`{"Version":1}`, "unknown field"},
		{`{"version":1}{}`, "one valid"},
		{`null`, "object"},
		{`{"version":1,"fs":null}`, "fs must be an object"},
		{`{"version":1,"fs":{"read":null}}`, "fs.read must be an array"},
		{`{"version":1,"fs":{"read":[null]}}`, "fs.read[0]"},
		{`{"version":1,"fs":{"read":["../file.txt"]}}`, "script-relative"},
		{`{"version":1,"fs":{"read":["\uD800.txt"]}}`, "surrogate"},
		{`{"version":1,"fs":{"read":["\uDC00.txt"]}}`, "surrogate"},
		{`{"version":1,"fs":{"read":["\uD83E\u0041.txt"]}}`, "surrogate"},
		{`{"version":1,"fs":{"read":[],"r\u0065ad":[]}}`, "duplicate key"},
		{`{"version":1,"fs":{"create":["../out.txt"]}}`, "script-relative"},
		{`{"version":1,"env":{"read":["CI=not-a-name"]}}`, "env.read"},
		{`{"version":1,"net":{"https":[{"host":"all","methods":["GET"]}]}}`, ".host"},
		{`{"version":1,"net":{"https":[{"host":"*.example.com","methods":["GET"]}]}}`, ".host"},
		{`{"version":1,"net":{"https":[{"host":"api.example.com","methods":["GET","POST"]}]}}`, ".methods"},
		{`{"version":1,"net":{"https":[{"host":"api.example.com"}]}}`, "requires both"},
		{`{"version":1,"net":{"https":[{"host":"api.example.com","methods":["GET"],"path":"/"}]}}`, "unknown field"},
		{"{\"version\":1,\"fs\":{\"read\":[\"\xff\"]}}", "UTF-8"},
	} {
		t.Run(tc.src, func(t *testing.T) {
			p, err := parseCapabilities([]byte(tc.src))
			if err == nil || !strings.Contains(err.Error(), tc.diagnostic) || !reflect.DeepEqual(p, cliCapabilities{}) {
				t.Fatalf("policy=%+v error=%v; want rejection containing %q", p, err, tc.diagnostic)
			}
		})
	}
}

func TestCapabilitiesCLIParity(t *testing.T) {
	t.Setenv("NUTRIA_CAPABILITIES_TEST", "synthetic")
	entry := writeFixture(t, `pkg main
import (io/text, os/env, os/cli, net/http)

fun Main() {
    match cli.Args()[0] {
        case "read" { Println(text.Load("data.txt")) }
        case "other-file" { Println(text.Load("other.txt")) }
        case "env" {
            match env.Lookup("NUTRIA_CAPABILITIES_TEST") {
                ok(value) { Println(value) }
                err(code, _) { Println(code) }
            }
        }
        case "https" { let _ = http.TryGetJSON("https://api.example.local/") }
        case "other-host" { let _ = http.TryGetJSON("https://other.example.com/?token=synthetic-secret") }
        case "other-env" { let _ = env.Lookup("NUTRIA_CAPABILITIES_UNGRANTED") }
        else { ret }
    }
}
`)
	for _, name := range []string{"data.txt", "other.txt"} {
		if err := os.WriteFile(filepath.Join(filepath.Dir(entry), name), []byte("script relative"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	policy := filepath.Join(t.TempDir(), "capabilities.json")
	if err := os.WriteFile(policy, []byte(`{"version":1,"fs":{"read":["data.txt"]},"env":{"read":["NUTRIA_CAPABILITIES_TEST"]},"net":{"https":[{"host":"api.example.local","methods":["GET"]}]}}`), 0600); err != nil {
		t.Fatal(err)
	}
	flags := []string{"--allow-net=api.example.local", "--allow-read=data.txt", "--allow-env=NUTRIA_CAPABILITIES_TEST"}
	// The .local host is recognized as granted, but the normal public-host
	// guard blocks it before DNS. This tests policy routing without networking.
	for _, tc := range []struct {
		arg                  string
		exit                 int
		output, diagnostic   string
		flagHint, policyHint string
	}{
		{"read", 0, "script relative\n", "", "", ""},
		{"env", 0, "synthetic\n", "", "", ""},
		{"other-file", 1, "", "other.txt", "--allow-read", "fs.read"},
		{"other-env", 1, "", "NUTRIA_CAPABILITIES_UNGRANTED", "--allow-env", "env.read"},
		{"https", 1, "", "non-public network destinations", "", ""},
		{"other-host", 1, "", "network access to other.example.com is not allowed", "--allow-net", "net.https"},
	} {
		t.Run(tc.arg, func(t *testing.T) {
			var first wireDiagnostic
			for i, grants := range [][]string{flags, {"--capabilities=" + policy}, {"--caps=" + policy}, {"--caps", policy}} {
				args := append(append([]string{"--diagnostic-format=json"}, grants...), entry, tc.arg)
				var out, stderr bytes.Buffer
				if status := runCLI(args, &out, &stderr); status != tc.exit || out.String() != tc.output || !strings.Contains(stderr.String(), tc.diagnostic) {
					t.Fatalf("grants %v: exit %d, stdout %q, stderr %q", grants, status, out.String(), stderr.String())
				}
				if tc.exit == 0 {
					if stderr.Len() != 0 {
						t.Fatalf("unexpected diagnostic: %q", stderr.String())
					}
					continue
				}
				var d wireDiagnostic
				if err := json.Unmarshal(stderr.Bytes(), &d); err != nil || d.Span == nil {
					t.Fatalf("bad diagnostic: %q", stderr.String())
				}
				wantHint := tc.policyHint
				if i == 0 {
					wantHint = tc.flagHint
				}
				if (wantHint == "" && d.Hint != "") || (wantHint != "" && !strings.Contains(d.Hint, wantHint)) ||
					(i != 0 && strings.Contains(d.Hint, "--allow-")) {
					t.Fatalf("hint = %q, want %q", d.Hint, wantHint)
				}
				d.Hint = ""
				if i == 0 {
					first = d
				} else if !reflect.DeepEqual(first, d) {
					t.Fatalf("diagnostics differ beyond hint: flags %+v, policy %+v", first, d)
				}
			}
		})
	}

	var out, stderr bytes.Buffer
	status := runCLI([]string{"--capabilities=" + policy, entry, "other-host"}, &out, &stderr)
	if status != 1 || out.Len() != 0 || strings.Contains(stderr.String(), "synthetic-secret") ||
		!strings.Contains(stderr.String(), "net.https") || !strings.Contains(stderr.String(), "other.example.com") {
		t.Fatalf("text denial: exit %d, stdout %q, stderr %q", status, out.String(), stderr.String())
	}
}

func TestCapabilitiesCLIValidation(t *testing.T) {
	// A valid check must not snapshot these env values or open the data file.
	t.Setenv("NUTRIA_CAPABILITIES_TEST", strings.Repeat("x", 64<<10))
	t.Setenv("NUTRIA_CAPABILITIES_TEST_2", "x")
	entry := writeFixture(t, "pkg main\nfun Main() { Println(\"ran\") }\n")
	valid := filepath.Join(t.TempDir(), "valid.json")
	invalid := filepath.Join(filepath.Dir(valid), "invalid.json")
	oversized := filepath.Join(filepath.Dir(valid), "oversized.json")
	for path, contents := range map[string]string{
		valid:     `{"version":1,"fs":{"read":["missing.txt"]},"env":{"read":["NUTRIA_CAPABILITIES_TEST","NUTRIA_CAPABILITIES_TEST_2"]}}`,
		invalid:   `{"version":1,"fs":{"raed":["missing.txt"]}}`,
		oversized: strings.Repeat(" ", capabilitiesLimit+1),
	} {
		if err := os.WriteFile(path, []byte(contents), 0600); err != nil {
			t.Fatal(err)
		}
	}
	var out, stderr bytes.Buffer
	for _, spelling := range []string{"--capabilities", "--caps"} {
		out.Reset()
		stderr.Reset()
		if status := runCLI([]string{"--check", spelling, valid, entry}, &out, &stderr); status != 0 || out.Len() != 0 || stderr.Len() != 0 {
			t.Fatalf("valid offline check with %s: exit %d, stdout %q, stderr %q", spelling, status, out.String(), stderr.String())
		}
	}
	for _, tc := range []struct {
		args    []string
		message string
	}{
		{[]string{"--capabilities=" + invalid, entry}, "raed"},
		{[]string{"--check", "--capabilities=" + invalid, entry}, "raed"},
		{[]string{"--check", "--caps=" + invalid, entry}, "raed"},
		{[]string{"--capabilities=" + oversized, entry}, "64 KiB"},
		{[]string{"--capabilities=" + filepath.Join(filepath.Dir(valid), "missing-policy.json"), entry}, "cannot stat"},
		{[]string{"--capabilities=" + filepath.Dir(valid), entry}, "regular file"},
		{[]string{"--capabilities=" + valid, "--allow-read=data.txt", entry}, "cannot be combined"},
		{[]string{"--allow-env=CI", "--capabilities=" + valid, entry}, "cannot be combined"},
		{[]string{"--capabilities=" + valid, "--allow-net=all", entry}, "cannot be combined"},
		{[]string{"--capabilities=" + valid, "--capabilities=" + valid, entry}, "exactly once"},
		{[]string{"--capabilities=", entry}, "exactly once"},
		{[]string{"--caps=" + valid, "--capabilities=" + valid, entry}, "exactly once"},
		{[]string{"--capabilities=" + valid, "--caps=" + valid, entry}, "exactly once"},
		{[]string{"--caps=", entry}, "exactly once"},
		{[]string{"--caps=" + valid, "--allow-read=data.txt", entry}, "cannot be combined"},
		{[]string{"--allow-clock=false", "--caps=" + valid, entry}, "cannot be combined"},
		{[]string{"--repl", "--capabilities=" + valid}, "native script"},
		{[]string{"--test-fixture", "--capabilities=" + valid, entry}, "native script"},
		{[]string{"--repl", "--caps=" + valid}, "native script"},
		{[]string{"--test-fixture", "--caps=" + valid, entry}, "native script"},
	} {
		t.Run(tc.message+strings.Join(tc.args, " "), func(t *testing.T) {
			out.Reset()
			stderr.Reset()
			status := runCLI(append([]string{"--diagnostic-format=json"}, tc.args...), &out, &stderr)
			var d wireDiagnostic
			if err := json.Unmarshal(stderr.Bytes(), &d); status != 2 || out.Len() != 0 || err != nil || d.Code != token.InvalidCapabilities || !strings.Contains(d.Message, tc.message) {
				t.Fatalf("exit %d, stdout %q, stderr %q", status, out.String(), stderr.String())
			}
		})
	}
}

func TestCapabilitiesCLIHelp(t *testing.T) {
	var out, stderr bytes.Buffer
	if status := runCLI([]string{"--help"}, &out, &stderr); status != 0 || stderr.Len() != 0 || !strings.Contains(out.String(), "--capabilities=FILE") || !strings.Contains(out.String(), "Use a policy file or individual grants, not both.") {
		t.Fatalf("help: exit %d, stdout %q, stderr %q", status, out.String(), stderr.String())
	}
}

func TestCapabilitiesCLIScriptArgsUntouched(t *testing.T) {
	entry := writeFixture(t, "pkg main\nimport os/cli\nfun Main() { Println(cli.Args()[0]) }\n")
	var out, stderr bytes.Buffer
	if status := runCLI([]string{entry, "--caps=policy.json"}, &out, &stderr); status != 0 || out.String() != "--caps=policy.json\n" || stderr.Len() != 0 {
		t.Fatalf("script args: exit %d, stdout %q, stderr %q", status, out.String(), stderr.String())
	}
}
