package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nutria-lang/nutriac/compiler"
	"github.com/nutria-lang/nutriac/token"
)

func TestPropertyCoverageAndExhaustiveCLI(t *testing.T) {
	path := filepath.Join(t.TempDir(), "main.nutria")
	src := `pkg main
import (core/test as assertion, os/cli)
fun check(n) {
    assertion.Equal(n, n)
    assertion.Equal(n, n)
}
fun pageSize(n: Int) Int {
    if n == 100 { ret 99 }
    ret n
}
test "guarded"(n: Int) {
    if n < 2 || n > 100 { ret }
    assertion.Equal(pageSize(n), n)
}
test "exhaustive"(n := 2..100) {
    assertion.Equal(pageSize(n), n)
}
test "partial"(n := 2..<5) {
    if n != 3 { ret }
    check(n)
}
test "actual runtime failure"(n: Int) {
    cli.Fail("first failure before an assertion")
}
test "ordinary smoke" {}
`
	if err := os.WriteFile(path, []byte(src), 0600); err != nil {
		t.Fatal(err)
	}
	type row struct {
		Status     string
		Diagnostic wireDiagnostic
		Property   *compiler.PropertyFailure
		Coverage   *compiler.PropertyCoverage
	}
	run := func(want int, args ...string) row {
		t.Helper()
		var out, diag bytes.Buffer
		code := runTestSuite(append(append([]string{"--diagnostic-format=json"}, args...), path), &out, &diag)
		var r row
		if code != want || diag.Len() > 0 || json.Unmarshal(out.Bytes(), &r) != nil {
			t.Fatalf("rc=%d stdout=%q stderr=%q", code, out.String(), diag.String())
		}
		return r
	}
	if r := run(1, "--match=guarded"); r.Diagnostic.Code != token.PropertyNotExercised || r.Property != nil ||
		r.Coverage == nil || *r.Coverage != (compiler.PropertyCoverage{Mode: "seeded", Attempts: 136}) {
		t.Fatalf("guarded case falsely passed: %+v", r)
	}
	if r := run(1, "--match=exhaustive", "--seed=99"); r.Diagnostic.Code != token.TestAssertion || r.Property == nil ||
		*r.Property != (compiler.PropertyFailure{Input: "100", Mode: "exhaustive"}) || r.Coverage == nil ||
		*r.Coverage != (compiler.PropertyCoverage{Mode: "exhaustive", Attempts: 99, Exercised: 99}) {
		t.Fatalf("bad exhaustive diagnostic: %+v", r)
	}
	if r := run(1, "--match=exhaustive", "--replay=100"); r.Property == nil || r.Property.Input != "100" || r.Property.Mode != "replay" {
		t.Fatalf("bad replay: %+v", r)
	}
	if r := run(1, "--match=partial"); r.Coverage == nil || r.Diagnostic.Code != token.PropertyNotExercised || r.Property == nil || r.Property.Input != "2" ||
		*r.Coverage != (compiler.PropertyCoverage{Mode: "exhaustive", Attempts: 1, Exercised: 0}) {
		t.Fatalf("assertions counted instead of inputs: %+v", r)
	}
	if r := run(1, "--match=actual runtime failure"); r.Diagnostic.Code != token.ProgramFailure ||
		r.Property == nil || r.Property.ShrunkInput != "" || r.Coverage == nil || r.Coverage.Attempts != 1 || r.Coverage.Exercised != 0 {
		t.Fatalf("unexpected runtime failure result: %+v", r)
	}
	if r := run(0, "--match=ordinary smoke"); r.Status != "pass" || r.Property != nil || r.Coverage != nil {
		t.Fatalf("ordinary smoke behavior changed: %+v", r)
	}
	var out, diag bytes.Buffer
	if rc := runTestSuite([]string{"--match=exhaustive", "--replay=101", path}, &out, &diag); rc != 2 ||
		out.Len() != 0 || !strings.Contains(diag.String(), "outside property range") {
		t.Fatalf("out-of-domain replay: rc=%d out=%q diag=%q", rc, out.String(), diag.String())
	}
}

func TestSeededShrinkPreservesOriginalReplay(t *testing.T) {
	path := filepath.Join(t.TempDir(), "main.nutria")
	src := `pkg main
import (core/test as verify, os/cli)
test "retry cap"(n: Int) {
    if n < 0 { ret }
    if n == 2 { cli.Fail("unrelated fatal error") }
    if n == 3 {
        verify.Equal(0, 1)
        ret
    }
    if n < 4 { ret }
    verify.Equal(n, 3)
}
`
	if err := os.WriteFile(path, []byte(src), 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ input, want string }{
		{"", "smaller input: 4"},
		{"9007199254740993", "Replayed input: 9007199254740993"},
		{"4", "Replayed input: 4"},
	} {
		var out, diag bytes.Buffer
		args := []string{"--match=retry cap"}
		if tc.input != "" {
			args = append(args, "--replay="+tc.input)
		}
		if code := runTestSuite(append(args, path), &out, &diag); code != 1 || !strings.Contains(diag.String(), tc.want) ||
			!strings.Contains(diag.String(), "N5001") || strings.Contains(diag.String(), "unrelated fatal error") {
			t.Fatalf("replay %q: rc=%d stdout=%q stderr=%q", tc.input, code, out.String(), diag.String())
		}
		if tc.input == "" && (!strings.Contains(diag.String(), "--replay=9007199254740993") || !strings.Contains(diag.String(), "--replay=4") ||
			!strings.Contains(diag.String(), "1/7 inputs reached an assertion")) {
			t.Fatalf("shrink lost provenance or counted probes: %s", diag.String())
		}
	}
}
