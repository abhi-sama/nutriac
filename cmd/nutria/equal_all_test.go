package main

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"
)

func runEqualAll(t *testing.T, body string, args ...string) (int, string, string) {
	t.Helper()
	path := writeFixture(t, "pkg main\nimport (core/test, collections/list)\n"+body+"\n")
	var out, diag bytes.Buffer
	code := runTestSuite(append(args, path), &out, &diag)
	return code, out.String(), diag.String()
}

func TestEqualAllReportsEveryMismatch(t *testing.T) {
	const body = `test "ranked" {
    test.EqualAll([
        ("the", "of"), (3, 3), ("was", "was"), (5, 2),
        (1, 1.0), ("1", 1), (null, false), ("a\n\u001b", "\t"),
    ])
}`
	details := []string{
		`[1] Expected "of", got "the"`,
		`[4] Expected 2, got 5`,
		`[5] Expected 1.0, got 1`,
		`[6] Expected 1, got "1"`,
		`[7] Expected false, got null`,
		`[8] Expected "\t", got "a\n\x1b"`,
	}
	code, out, diag := runEqualAll(t, body)
	_, report, found := strings.Cut(diag, ":4:18: error[N5001]: 6 of 8 assertions failed\n")
	want := "4 |     test.EqualAll([\n  |                  ^\n" + strings.Join(details, "\n") + "\n"
	if code != 1 || out != "0 passed, 1 failed\n" || !found || report != want {
		t.Fatalf("status=%d out=%q\ngot  %q\nwant %q", code, out, diag, want)
	}

	code, out, diag = runEqualAll(t, body, "--diagnostic-format=json")
	var row struct{ Diagnostic wireDiagnostic }
	if err := json.Unmarshal([]byte(out), &row); err != nil || code != 1 || diag != "" {
		t.Fatalf("status=%d out=%q diag=%q: %v", code, out, diag, err)
	}
	if d := row.Diagnostic; d.Code != "N5001" || d.Message != "6 of 8 assertions failed" || !reflect.DeepEqual(d.Details, details) {
		t.Fatalf("diagnostic %+v", d)
	}
}

func TestEqualAllBoundsItsReport(t *testing.T) {
	code, _, diag := runEqualAll(t, `test "many" {
    let long = "`+strings.Repeat("x", 5000)+`"
    let pairs = [(long, "")]
    for i := 2..250 { list.Append(pairs, (i, -i)) }
    test.EqualAll(pairs)
}`)
	lines := strings.Split(strings.TrimSpace(diag), "\n")
	if code != 1 || !strings.HasSuffix(lines[1], "250 of 250 assertions failed") {
		t.Fatalf("status=%d diag=%q", code, diag)
	}
	details := lines[4:]
	if len(details) != 101 || details[0] != `[1] Expected "", got "`+strings.Repeat("x", 96)+`"...` ||
		details[99] != "[100] Expected -100, got 100" || details[100] != "... and 150 more" {
		t.Fatalf("%d details: %q", len(details), details)
	}
}

func TestEqualAllInProperties(t *testing.T) {
	// Input 0 is smaller but breaks another pair, so it is not the same failure.
	code, _, diag := runEqualAll(t, `test "shrinks"(n: Int) {
    test.EqualAll([(n < -100, false), (n == 0, false)])
}`)
	if code != 1 || !strings.Contains(diag, "[1] Expected false, got true\n") ||
		!strings.Contains(diag, "smaller input: -101\n") {
		t.Fatalf("status=%d diag=%q", code, diag)
	}
	// Only the first pair that differs identifies the failure.
	if _, _, diag := runEqualAll(t, `test "shrinks"(n: Int) {
    test.EqualAll([(n < 0, false), (n < -100, false)])
}`); !strings.Contains(diag, "2 of 2 assertions failed") || !strings.Contains(diag, "smaller input: -1\n") {
		t.Fatalf("diag=%q", diag)
	}
	if code, out, diag := runEqualAll(t, `test "covered"(n := 1..3) { test.EqualAll([(n, n), (n > 0, true)]) }`); code != 0 ||
		!strings.Contains(out, "exhaustive: 3/3 inputs reached an assertion") {
		t.Fatalf("status=%d out=%q diag=%q", code, out, diag)
	}
	// Rejected before any comparison, so no input reached an assertion.
	if _, _, diag := runEqualAll(t, `test "empty"(n := 1..3) { test.EqualAll([]) }`); !strings.Contains(diag, "exhaustive: 0/1 inputs") {
		t.Fatalf("diag=%q", diag)
	}
}

func TestEqualAllDisambiguatesLongUnicodeStrings(t *testing.T) {
	prefix := strings.Repeat("é", 48)
	body := `test "long" { test.EqualAll([("` + prefix + `🙂", "` + prefix + `🙃")]) }`
	code, _, diag := runEqualAll(t, body)
	if code != 1 || !strings.Contains(diag, "error[N5001]") || !strings.Contains(diag, "byte offset 99") || !strings.Contains(diag, "from byte 96") || !strings.Contains(diag, `Expected "🙃", got "🙂"`) || !utf8.ValidString(diag) {
		t.Fatalf("status=%d diag=%q", code, diag)
	}
	code, out, diag := runEqualAll(t, body, "--diagnostic-format=json")
	var row struct{ Diagnostic wireDiagnostic }
	if err := json.Unmarshal([]byte(out), &row); err != nil || code != 1 || diag != "" {
		t.Fatalf("status=%d out=%q diag=%q err=%v", code, out, diag, err)
	}
	if len(row.Diagnostic.Details) != 1 || !strings.Contains(row.Diagnostic.Details[0], `Expected "🙃", got "🙂"`) || !strings.Contains(row.Diagnostic.Details[0], "byte offset 99") {
		t.Fatal(row.Diagnostic)
	}
}
