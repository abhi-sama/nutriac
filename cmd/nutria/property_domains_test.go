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

func TestFiniteDomainCLI(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "events"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "events", "event.nutria"), []byte("pkg events\nenum Event { Stop, Start }\nenum hidden { A }\n"), 0600); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "main.nutria")
	source := `pkg main
import (core/test as verify, "events" as ev, os/cli)
enum Phase { Idle, Running }
enum Event { Stop, Start }
fun Main() {}
fun assertion(v: Bool) { verify.Equal(v, true) }
test "product"(
    phase := Phase,
    event := ev.Event,
    enabled := Bool,
    retries := 0..<2
) {
    assertion(phase == Phase.Idle || phase == Phase.Running)
    assertion(event == ev.Event.Stop || event == ev.Event.Start)
    verify.Equal(retries < 2, true)
    verify.Equal(enabled == true || enabled == false, true)
    ret
}
test "failure"(phase := Phase, event := ev.Event, enabled := Bool, retries := 0..1) {
    if phase == Phase.Running && event == ev.Event.Stop && enabled && retries == 1 { ret }
    verify.Equal(true, true)
}
test "assertion fail"(phase := Phase) { verify.Equal(phase == Phase.Running, true) }
test "runtime fail"(phase := Phase) { cli.Fail("fatal before assertion") }
`
	if err := os.WriteFile(path, []byte(source), 0600); err != nil {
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
		if code != want || diag.Len() != 0 || json.Unmarshal(out.Bytes(), &r) != nil {
			t.Fatalf("code=%d out=%s diag=%s", code, &out, &diag)
		}
		return r
	}
	if r := run(0, "--match=product"); r.Coverage == nil || r.Coverage.Attempts != 16 || r.Coverage.Exercised != 16 {
		t.Fatalf("product %+v", r)
	}
	r := run(1, "--match=failure")
	want := "Phase.Running,ev.Event.Stop,true,1"
	if r.Property == nil || r.Property.Input != want || r.Property.Mode != "exhaustive" || r.Diagnostic.Code != token.PropertyNotExercised || r.Coverage.Attempts != 12 || r.Coverage.Exercised != 11 {
		t.Fatalf("failure %+v property=%+v coverage=%+v", r, r.Property, r.Coverage)
	}
	if r := run(1, "--match=failure", "--replay="+want); r.Property == nil || r.Property.Input != want || r.Property.Mode != "replay" || r.Coverage.Attempts != 1 {
		t.Fatalf("replay %+v", r)
	}
	if r := run(1, "--match=assertion fail"); r.Property == nil || r.Property.Input != "Phase.Idle" || r.Diagnostic.Code != token.TestAssertion {
		t.Fatalf("single enum %+v", r)
	}
	if r := run(1, "--match=runtime fail"); r.Property == nil || r.Property.Input != "Phase.Idle" || r.Diagnostic.Code != token.ProgramFailure || r.Coverage.Exercised != 0 {
		t.Fatalf("runtime failure %+v", r)
	}
	for _, bad := range []string{"Phase.Running,Event.Stop,true,1", "Phase.Running,ev.Event.Stop,1,1", "Phase.Running,ev.Event.Stop,true,2", "Phase.Running,ev.Event.Stop,true"} {
		var out, diag bytes.Buffer
		if rc := runTestSuite([]string{"--match=failure", "--replay=" + bad, path}, &out, &diag); rc != 2 || out.Len() != 0 {
			t.Fatalf("bad replay %q: %d %s %s", bad, rc, &out, &diag)
		}
	}
	// Reorder variants: replay still selects the exact value.
	if err := os.WriteFile(path, []byte(strings.Replace(source, "enum Phase { Idle, Running }", "enum Phase { Running, Idle }", 1)), 0600); err != nil {
		t.Fatal(err)
	}
	if r := run(1, "--match=failure", "--replay="+want); r.Property == nil || r.Property.Input != want {
		t.Fatalf("reordered replay %+v", r)
	}
}

func TestFiniteDomainRejectedBeforeExecution(t *testing.T) {
	for _, domain := range []string{"a := 0..128, b := Bool", "a := Missing", "a := Float", "a := 0..1, b: Int", "a: Int, b := Bool", "a: Int, b: Int"} {
		t.Run(domain, func(t *testing.T) {
			path := writeFixture(t, "pkg main\nfun Main() {}\ntest \"bad\"("+domain+") {}\n")
			var out, diag bytes.Buffer
			if rc := runCLI([]string{"--check", "--diagnostic-format=json", path}, &out, &diag); rc != 1 || !strings.Contains(diag.String(), token.InvalidPropertyDomain) {
				t.Fatalf("check: code=%d %s %s", rc, &out, &diag)
			}
			out.Reset()
			diag.Reset()
			if rc := runTestSuite([]string{path}, &out, &diag); rc != 2 || out.Len() != 0 || !strings.Contains(diag.String(), token.InvalidPropertyDomain) {
				t.Fatalf("test: code=%d %s %s", rc, &out, &diag)
			}
		})
	}
}

func TestFiniteDomainImportedTestsIgnored(t *testing.T) {
	root := t.TempDir()
	pkg := filepath.Join(root, "events")
	if err := os.Mkdir(pkg, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pkg, "event.nutria"), []byte(`pkg events
enum Event { Stop, Start }
test "duplicate" {}
test "duplicate" {}
`), 0600); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "main.nutria")
	source := `pkg main
import (core/test, "events" as ev)
fun Main() {}
test "root"(e := ev.Event) { test.Equal(e == ev.Event.Stop || e == ev.Event.Start, true) }
`
	if err := os.WriteFile(path, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"--check", path}, {"inspect", "--format=json", path}, {"test", path}} {
		var out, diag bytes.Buffer
		if rc := runCLI(args, &out, &diag); rc != 0 || diag.Len() != 0 {
			t.Errorf("%v: code=%d out=%s diag=%s", args, rc, &out, &diag)
		}
	}
	if err := os.WriteFile(path, []byte(strings.Replace(source, "e := ev.Event", "e := ev.Event, n := 0..128", 1)), 0600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"--check", path}, {"inspect", "--format=json", path}, {"test", path}} {
		var out, diag bytes.Buffer
		if rc := runCLI(args, &out, &diag); rc == 0 || !strings.Contains(diag.String(), token.InvalidPropertyDomain) {
			t.Errorf("%v: code=%d out=%s diag=%s", args, rc, &out, &diag)
		}
	}
}
