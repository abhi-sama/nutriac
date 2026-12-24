package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/nutria-lang/nutriac/token"
)

func checkBodies(t *testing.T, args ...string) (string, int) {
	t.Helper()
	var out, diag bytes.Buffer
	code := runCLI(append([]string{"--check", "--tests"}, args...), &out, &diag)
	if out.Len() != 0 {
		t.Fatalf("a check wrote to stdout: %q", &out)
	}
	return diag.String(), code
}

// runnerDiagnostics collects what nutria test reports, one JSON object per line,
// whether it is a setup error on stderr or a failed case on stdout.
func runnerDiagnostics(t *testing.T, path string) string {
	t.Helper()
	var out, diag bytes.Buffer
	runCLI([]string{"test", "--diagnostic-format=json", path}, &out, &diag)
	dec := json.NewDecoder(&out)
	for dec.More() {
		var row struct{ Diagnostic json.RawMessage }
		if err := dec.Decode(&row); err != nil {
			t.Fatal(err)
		}
		if row.Diagnostic != nil {
			diag.Write(append(row.Diagnostic, '\n'))
		}
	}
	return diag.String()
}

func TestCheckTestsMatchesRunner(t *testing.T) {
	const enum = "enum Phase { Idle, Running }\n"
	for _, tc := range []struct{ name, source, code string }{
		{"undefined name", "fun Main() {}\ntest \"t\" {\n    Println(zz)\n}\n", token.UndefinedName},
		{"undefined name with a hint", "fun Main() {}\ntest \"t\" {\n    let total = 1\n    Println(totl)\n}\n", token.UndefinedName},
		{"undeclared assignment", "test \"t\" { total = 1 }\n", "N0000"},
		{"compound assignment", "test \"t\" { total += 1 }\n", token.UndefinedName},
		{"import shadow", "import math\ntest \"t\" { let math = 1 }\n", token.ImportShadow},
		{"unreachable", "test \"t\" {\n    return\n    Println(1)\n}\n", token.UnreachableCode},
		{"closure capture", "test \"t\" {\n    let n = 1\n    let f = fun() { n = 2 }\n    f()\n}\n", token.InvalidCapture},
		{"value return", "test \"t\" { return 1 }\n", token.InvalidTestReturn},
		{"seeded property", "test \"t\"(n: Int) { Println(m) }\n", token.UndefinedName},
		{"finite domains", enum + "test \"t\"(p := Phase, on := Bool, n := 0..3) { Println(p, on, n, q) }\n", token.UndefinedName},
		{"invalid domain", "test \"t\"(p := Missing) {}\n", token.InvalidPropertyDomain},
		{"later test only", "test \"good\" { Println(1) }\ntest \"bad\" { Println(zz) }\n", token.UndefinedName},
		{"several tests", "test \"a\" { Println(x) }\ntest \"b\" {}\ntest \"c\" { Println(y) }\n", token.UndefinedName},
		{"duplicate names", "test \"t\" {}\ntest \"t\" {}\n", "N0000"},
		{"not a main package", "test \"t\" { Println(zz) }\n", token.UndefinedName},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pkg := "pkg main\n"
			if tc.name == "not a main package" {
				pkg = "pkg lib\n"
			}
			path := writeFixture(t, pkg+tc.source)
			want := runnerDiagnostics(t, path)
			got, code := checkBodies(t, "--diagnostic-format=json", path)
			if code != 1 || got != want || !strings.Contains(got, `"code":"`+tc.code+`"`) {
				t.Fatalf("status %d\n check: %s\nrunner: %s", code, got, want)
			}
		})
	}
}

func TestCheckTestsReportsMainAndTestsInSourceOrder(t *testing.T) {
	path := writeFixture(t, "pkg main\ntest \"first\" { Println(a) }\nfun Main() { Println(b) }\ntest \"last\" { Println(c) }\n")
	diag, code := checkBodies(t, path)
	a, b, c := strings.Index(diag, "undefined name a"), strings.Index(diag, "undefined name b"), strings.Index(diag, "undefined name c")
	if code != 1 || a < 0 || b < a || c < b {
		t.Fatalf("status %d: %s", code, diag)
	}
}

func TestCheckTestsNeverExecutes(t *testing.T) {
	path := writeFixture(t, `pkg main
import (core/test, datetime, enc/json, net/http)
fun Main() { Println("main ran") }
test "prints" { Println("test ran") }
test "fails" { test.Equal(1, 2) }
test "loops" { for true {} }
test "needs hosts" {
    json.Load("absent.json")
    datetime.Now()
    http.TryGetJSON("https://example.com")
}
test "property fails"(n: Int) { test.Equal(n, n + 1) }
test "domain fails"(on := Bool) { test.Equal(on, 3) }
`)
	if diag, code := checkBodies(t, path); code != 0 || diag != "" {
		t.Fatalf("status %d: %s", code, diag)
	}
	if n := strings.Count(runnerDiagnostics(t, path), "\n"); n != 5 {
		t.Fatalf("wanted five tests to fail when they run, got %d", n)
	}
}

func TestCheckTestsMainRequirement(t *testing.T) {
	for _, tc := range []struct {
		source, want string
	}{
		{"pkg main\ntest \"t\" {}\n", ""},
		{"pkg lib\ntest \"t\" {}\nfun Main(n) {}\n", ""},
		{"pkg main\n", "exactly one Main"},
		{"pkg lib\n", "must be named main"},
		{"pkg main\nfun Main(n) {}\ntest \"t\" {}\n", token.ArgumentCount},
		{"pkg main\nfun Main() { return 1 }\ntest \"t\" {}\n", token.InvalidMainReturn},
	} {
		diag, code := checkBodies(t, writeFixture(t, tc.source))
		if (code == 0) != (tc.want == "") || !strings.Contains(diag, tc.want) || code == 0 && diag != "" {
			t.Errorf("%q: status %d: %s", tc.source, code, diag)
		}
	}
}

func TestCheckTestsSetupMatchesRunner(t *testing.T) {
	path := writeFixture(t, "pkg main\nfun Main() {}\ntest \"a\" { Println(\"ran\") }\ntest \"b\" {}\n")
	root := filepath.Dir(path)
	for _, tc := range []struct{ manifest, want string }{
		{`{"bogus":1}`, "unknown field"},
		{`{"fixtures":{"typo":[]}}`, "unknown test"},
		{`{"http":{"a":{"http://example.com":{}}}}`, "absolute HTTPS URL"},
		{`{"http":{"a":{"https://example.com":{"body_file":"absent.json"}}}}`, "absent.json"},
		{`{"fixtures":{"b":["absent.json"]}}`, "absent.json"},
		{`{"fixtures":{"a":["../outside.json"]}}`, "unsafe test file path"},
		{`{"fixtures":{"a":["absent-a.json"],"b":["absent-b.json"]}}`, "absent-b.json"},
		// The whole manifest is validated before any test's files are copied.
		{`{"fixtures":{"a":["absent.json"],"typo":[]}}`, "unknown test"},
		{`{"fixtures":{"a":["absent.json"]},"http":{"b":{"http://example.com":{}}}}`, "absolute HTTPS URL"},
		{`{"fixtures":{"a":["absent.json"]},"fatal":[{"name":"a","entry":"f.nutria"}]}`, "duplicate fatal fixture"},
	} {
		if err := os.WriteFile(filepath.Join(root, suiteManifest), []byte(tc.manifest), 0600); err != nil {
			t.Fatal(err)
		}
		want := runnerDiagnostics(t, path)
		got, code := checkBodies(t, "--diagnostic-format=json", path)
		if code != 1 || got != want || !strings.Contains(got, tc.want) {
			t.Errorf("%s: status %d\n check: %s\nrunner: %s", tc.manifest, code, got, want)
		}
		var out, diag bytes.Buffer
		if code := runCLI([]string{"--check", path}, &out, &diag); code != 0 || diag.Len() != 0 {
			t.Errorf("plain check: status %d: %s", code, &diag)
		}
	}
	// Fatal fixtures are separate programs. They run only under nutria test.
	if err := os.WriteFile(filepath.Join(root, suiteManifest), []byte(`{"fatal":[{"name":"f","entry":"absent.nutria"}]}`), 0600); err != nil {
		t.Fatal(err)
	}
	if diag, code := checkBodies(t, path); code != 0 || diag != "" {
		t.Errorf("fatal fixture: status %d: %s", code, diag)
	}
}

func TestCheckTestsIgnoresImportedTests(t *testing.T) {
	path := writeFixture(t, "pkg main\nimport helper\nfun Main() { helper.Run() }\ntest \"t\" { helper.Run() }\n")
	dir := filepath.Join(filepath.Dir(path), "helper")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "helper.nutria"), []byte("pkg helper\nfun Run() {}\ntest \"t\" { Println(zz) }\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if diag, code := checkBodies(t, path); code != 0 || diag != "" {
		t.Fatalf("status %d: %s", code, diag)
	}
	entry, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("pkg main\nimport helper\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if diag, code := checkBodies(t, path); code != 1 || !strings.Contains(diag, "exactly one Main") {
		t.Fatalf("imported tests waived Main: status %d: %s", code, diag)
	}
	if err := os.WriteFile(path, entry, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(filepath.Dir(path), "sibling.nutria"), []byte("pkg main\ntest \"other\" { Println(zz) }\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if diag, code := checkBodies(t, path); code != 1 || !strings.Contains(diag, "sibling.nutria:2:24: error[N2001]") {
		t.Fatalf("sibling file: status %d: %s", code, diag)
	}
}

func TestCheckTestsOptions(t *testing.T) {
	bad := writeFixture(t, "pkg main\nimport os/cli\nfun Main() { Println(Len(cli.Args())) }\ntest \"t\" { Println(zz) }\n")
	policy := filepath.Join(filepath.Dir(bad), "policy.json")
	if err := os.WriteFile(policy, []byte(`{"version":1,"clock":{"read":true}}`), 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		args []string
		code int
		out  string
		diag string
	}{
		{"plain check skips bodies", []string{"--check", bad}, 0, "", ""},
		{"explicitly off", []string{"--check", "--tests=false", bad}, 0, "", ""},
		{"either order", []string{"--tests", "--check", bad}, 1, "", "N2001"},
		{"policy", []string{"--check", "--tests", "--caps=" + policy, bad}, 1, "", "N2001"},
		{"missing policy", []string{"--check", "--tests", "--capabilities=" + policy + ".absent", bad}, 2, "", token.InvalidCapabilities},
		{"grant", []string{"--check", "--tests", "--allow-clock", bad}, 2, "", "native script runs"},
		{"without check", []string{"--tests", bad}, 2, "", "--tests requires --check"},
		{"repl", []string{"--repl", "--tests"}, 2, "", "--tests requires --check"},
		{"script argument", []string{bad, "--tests"}, 0, "1\n", ""},
		{"after a checked script", []string{"--check", bad, "--tests"}, 2, "", "usage:"},
		{"no script", []string{"--check", "--tests"}, 2, "", "usage:"},
		{"color", []string{"--check", "--tests", "--color=always", bad}, 1, "", "\x1b[1;31merror[N2001]"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out, diag bytes.Buffer
			if code := runCLI(tc.args, &out, &diag); code != tc.code || out.String() != tc.out ||
				!strings.Contains(diag.String(), tc.diag) || tc.diag == "" && diag.Len() != 0 {
				t.Fatalf("status %d, stdout %q, stderr %q", code, &out, &diag)
			}
		})
	}
}

func TestCheckTestsAcceptsExamples(t *testing.T) {
	entries, err := filepath.Glob("../../examples/*/main.nutria")
	if err != nil || len(entries) == 0 {
		t.Fatalf("no example packages: %v", err)
	}
	for _, entry := range entries {
		if diag, code := checkBodies(t, entry); code != 0 || diag != "" {
			t.Errorf("%s: status %d: %s", entry, code, diag)
		}
	}
}

// The runner copies sources by their resolved path, so an import that goes
// through a symbolic link loads in place but not in a test's directory.
func TestCheckTestsLoadsTheStagedCopy(t *testing.T) {
	path := writeFixture(t, `pkg main
import alias
fun Main() {}
test "a" { alias.Call() }
test "property"(n: Int) { alias.Call() }
`)
	dir := filepath.Join(filepath.Dir(path), "helper")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "lib.nutria"), []byte("pkg helper\nfun Call() { Println(\"ran\") }\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("helper", filepath.Join(filepath.Dir(path), "alias")); err != nil {
		t.Skip(err)
	}
	var out, diag bytes.Buffer
	if code := runCLI([]string{"--check", path}, &out, &diag); code != 0 || diag.Len() != 0 {
		t.Fatalf("plain check: status %d: %s", code, &diag)
	}
	stagingDir := regexp.MustCompile(`nutria-test-\d+`)
	want := stagingDir.ReplaceAllString(runnerDiagnostics(t, path), "nutria-test")
	got, code := checkBodies(t, "--diagnostic-format=json", path)
	got = stagingDir.ReplaceAllString(got, "nutria-test")
	if code != 1 || got != want || strings.Count(got, `"span":[2,8,2,8]`) != 2 || !strings.Contains(got, "cannot resolve") {
		t.Fatalf("status %d\n check: %s\nrunner: %s", code, got, want)
	}
}

func TestCheckTestsDiagnosticLimit(t *testing.T) {
	var source strings.Builder
	source.WriteString("pkg main\nfun Main() {}\n")
	fixtures := make(map[string][]string)
	for i := 0; i < 120; i++ {
		name := fmt.Sprintf("t%03d", i)
		fmt.Fprintf(&source, "test %q { Println(%s) }\n", name, name)
		fixtures[name] = []string{name + ".json"}
	}
	check := func(path string, want []string) {
		t.Helper()
		diag, code := checkBodies(t, path)
		at := -1
		for i, message := range want {
			next := strings.Index(diag, message)
			if next <= at {
				t.Fatalf("diagnostic %d is missing or out of order: %q", i, message)
			}
			at = next
		}
		if n := strings.Count(diag, "error["); code != 1 || n != 100 {
			t.Fatalf("status %d, wanted exactly 100 diagnostics, got %d", code, n)
		}
	}
	manifest, err := json.Marshal(testManifest{Fixtures: fixtures})
	if err != nil {
		t.Fatal(err)
	}
	// Source and setup errors share the limit. The first tests also have a
	// source error, and every test has a setup error.
	for _, bad := range []int{120, 100, 60, 0} {
		code := regexp.MustCompile(`Println\(t\d+\)`).ReplaceAllStringFunc(source.String(), func(body string) string {
			if body >= fmt.Sprintf("Println(t%03d)", bad) {
				return ""
			}
			return body
		})
		path := writeFixture(t, code)
		if err := os.WriteFile(filepath.Join(filepath.Dir(path), suiteManifest), manifest, 0600); err != nil {
			t.Fatal(err)
		}
		var want []string
		for i := 0; i < bad; i++ {
			want = append(want, fmt.Sprintf("undefined name t%03d", i))
		}
		for i := 0; i < 120; i++ {
			want = append(want, fmt.Sprintf("t%03d.json", i))
		}
		check(path, want[:100])
	}
}

func TestCheckTestsReportsSourceAndSetup(t *testing.T) {
	const missing = `{"fixtures":{"a":["absent.json"]}}`
	for _, tc := range []struct {
		name, source, manifest string
		want                   []string // in order, one per diagnostic
	}{
		{"error in another test", "test \"a\" {}\ntest \"b\" { Println(zz) }\n", missing, []string{token.UndefinedName, "absent.json"}},
		{"error only the checker finds", "fun F(n) {}\ntest \"a\" { if false { F() } }\n", missing, []string{token.ArgumentCount, "absent.json"}},
		// Discovery stops at the same source error, so it is not repeated.
		{"error outside test bodies", "fun Main() { Println(zz) }\ntest \"a\" {}\n", missing, []string{token.UndefinedName}},
		{"syntax error", "test \"a\" { return 1 }\n", missing, []string{token.InvalidTestReturn}},
		{"manifest read before discovery", "fun Main() { Println(zz) }\ntest \"a\" {}\n", `{"bogus":1}`, []string{token.UndefinedName, "unknown field"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := writeFixture(t, "pkg main\n"+tc.source)
			if err := os.WriteFile(filepath.Join(filepath.Dir(path), suiteManifest), []byte(tc.manifest), 0600); err != nil {
				t.Fatal(err)
			}
			diag, code := checkBodies(t, "--diagnostic-format=json", path)
			lines := strings.Split(strings.TrimSpace(diag), "\n")
			if code != 1 || len(lines) != len(tc.want) {
				t.Fatalf("status %d, wanted %d diagnostics: %s", code, len(tc.want), diag)
			}
			for i, want := range tc.want {
				if !strings.Contains(lines[i], want) {
					t.Errorf("diagnostic %d: wanted %q, got %s", i, want, lines[i])
				}
			}
			for _, want := range strings.Split(strings.TrimSpace(runnerDiagnostics(t, path)), "\n") {
				if strings.Count(diag, want) != 1 {
					t.Errorf("wanted the runner's diagnostic once: %s\ngot: %s", want, diag)
				}
			}
		})
	}
}
