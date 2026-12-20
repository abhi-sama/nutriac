package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestClockCLI(t *testing.T) {
	dir := t.TempDir()
	write := func(name, content string) string {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	entry := write("main.nutria", `pkg main
import datetime

fun Current() datetime.Timestamp {
    ret datetime.Now()
}

fun Main() { Println(datetime.Format(Current())) }

test "no host clock" { Current() }
`)
	policy := write("allow.json", `{"version":1,"clock":{"read":true}}`)
	deny := write("deny.json", `{"version":1,"clock":{"read":false}}`)
	for _, tc := range []struct {
		name  string
		flags []string
		hint  string
		code  int
		live  bool
	}{
		{"default deny", []string{"--diagnostic-format=json", entry}, "--allow-clock", 1, false},
		{"script arguments do not grant", []string{"--diagnostic-format=json", entry, "--allow-clock"}, "--allow-clock", 1, false},
		{"flag", []string{"--allow-clock", entry}, "", 0, true},
		{"policy", []string{"--capabilities=" + policy, entry}, "", 0, true},
		{"policy false", []string{"--diagnostic-format=json", "--capabilities=" + deny, entry}, "clock.read", 1, false},
		{"mixed", []string{"--capabilities=" + policy, "--allow-clock=false", entry}, "cannot be combined", 2, false},
		{"check", []string{"--check", entry}, "", 0, false},
		{"check policy", []string{"--check", "--capabilities=" + policy, entry}, "", 0, false},
		{"check flag", []string{"--check", "--allow-clock", entry}, "native script runs", 2, false},
		{"repl", []string{"--repl", "--allow-clock"}, "native script runs", 2, false},
		{"fixture grant", []string{"--test-fixture", "--allow-clock", entry}, "native script runs", 2, false},
		{"fixture denied", []string{"--test-fixture", entry}, "N3033", 1, false},
		{"test denied", []string{"test", entry}, "N3033", 1, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out, stderr bytes.Buffer
			before := time.Now().UTC()
			code := runCLI(tc.flags, &out, &stderr)
			after := time.Now().UTC()
			if code != tc.code || !strings.Contains(out.String()+stderr.String(), tc.hint) {
				t.Fatalf("status=%d stdout=%q stderr=%q", code, &out, &stderr)
			}
			if tc.live {
				s := strings.TrimSpace(out.String())
				instant, err := time.Parse(time.RFC3339Nano, s)
				if err != nil || !strings.HasSuffix(s, "Z") || instant.Before(before) || instant.After(after) || stderr.Len() != 0 {
					t.Fatalf("expected the UTC wall time of the call; got %q, %v, stderr=%q", s, err, &stderr)
				}
			} else if tc.code == 0 && (out.Len() != 0 || stderr.Len() != 0) {
				t.Fatalf("checking should not run the script, stdout=%q stderr=%q", &out, &stderr)
			} else if strings.Contains(tc.flags[0], "diagnostic-format") && !strings.Contains(stderr.String(), `"code":"N3033"`) {
				t.Fatalf("wanted a typed clock denial, stderr=%q", &stderr)
			}
		})
	}
}

func TestClockPolicySchema(t *testing.T) {
	for _, policy := range []string{
		`{"version":1,"clock":null}`,
		`{"version":1,"clock":{"read":null}}`,
		`{"version":1,"clock":{"read":"true"}}`,
		`{"version":1,"clock":{"write":true}}`,
		`{"version":1,"clock":{"read":true,"re\u0061d":false}}`,
		`{"version":1,"clock":{"read":true},"clock":{}}`,
	} {
		if got, err := parseCapabilities([]byte(policy)); err == nil || got.clock {
			t.Errorf("accepted invalid clock policy %q: %+v, %v", policy, got, err)
		}
	}
	for _, policy := range []string{`{"version":1}`, `{"version":1,"clock":{}}`, `{"version":1,"clock":{"read":false}}`} {
		if got, err := parseCapabilities([]byte(policy)); err != nil || got.clock {
			t.Errorf("expected default deny for %q: %+v, %v", policy, got, err)
		}
	}
}
