package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/nutria-lang/nutriac/token"
)

func TestMainRejectsValueReturnsBeforeExecution(t *testing.T) {
	for _, tc := range []struct {
		name, declaration string
		span              token.Span
	}{
		{"contract", "fun Main() Result { ret strconv.TryParseInt(\"oops\") }", token.Span{3, 12, 3, 18}},
		{"failed result", "fun Main() {\n    Println(\"no output\")\n    ret strconv.TryParseInt(\"oops\")\n}", token.Span{5, 5, 5, 8}},
		{"constructed failure", "fun Main() { return result.Failure(\"bad\", \"message\") }", token.Span{3, 14, 3, 20}},
		{"constructed success", "fun Main() { return result.Success(null) }", token.Span{3, 14, 3, 20}},
		{"null", "fun Main() { ret null }", token.Span{3, 14, 3, 17}},
		{"if", "fun Main() { if false { ret 1 } }", token.Span{3, 25, 3, 28}},
		{"else", "fun Main() { if true {} else { ret 1 } }", token.Span{3, 32, 3, 35}},
		{"loop", "fun Main() { for i := [] { ret i } }", token.Span{3, 28, 3, 31}},
		{"value match", "fun Main() {\n    match 0 {\n        case 0 {}\n        else { ret null }\n    }\n}", token.Span{6, 16, 6, 19}},
		{"result match", "fun Main() {\n    match strconv.TryParseInt(\"0\") {\n        ok(n) { ret n }\n        err(_, _) {}\n    }\n}", token.Span{5, 17, 5, 20}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := writeFixture(t, "pkg main\nimport (strconv, core/result)\n"+tc.declaration+"\n")
			for _, check := range []bool{false, true} {
				args := []string{"--diagnostic-format=json"}
				if check {
					args = append(args, "--check")
				}
				var stdout, stderr bytes.Buffer
				status := runCLI(append(args, path), &stdout, &stderr)
				if !check && (status != 1 || stdout.Len() != 0) {
					t.Fatalf("exit %d, stdout %q, stderr %q", status, stdout.String(), stderr.String())
				}
				if status != 1 {
					t.Fatalf("check exit %d, stdout %q, stderr %q", status, stdout.String(), stderr.String())
				}
				found := false
				for _, line := range strings.Split(strings.TrimSpace(stderr.String()), "\n") {
					var d wireDiagnostic
					if err := json.Unmarshal([]byte(line), &d); err != nil {
						t.Fatal(err)
					}
					if d.Code == token.InvalidMainReturn && d.Span != nil && *d.Span == tc.span {
						found = true
					}
				}
				if !found {
					t.Fatalf("check=%t: expected %s at %v, got %q", check, token.InvalidMainReturn, tc.span, stderr.String())
				}
			}
		})
	}
}

func TestMainProcedureExit(t *testing.T) {
	for _, tc := range []struct {
		name, body, stdout, diagnostic string
		exit                           int
	}{
		{"fallthrough and helper returns", "let f = fun() { ret 2 }; Println(Value(), f())", "1 2\n", "", 0},
		{"bare ret", "if true { ret }; Println(\"unreached\")", "", "", 0},
		{"explicit failure", "cli.Fail(\"bad input\")", "", token.ProgramFailure, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := writeFixture(t, "pkg main\nimport os/cli\nfun Value() Int { ret 1 }\nfun Main() { "+tc.body+" }\n")
			var stdout, stderr bytes.Buffer
			if got := runCLI([]string{"--color=never", path}, &stdout, &stderr); got != tc.exit ||
				stdout.String() != tc.stdout || (tc.diagnostic == "" && stderr.Len() != 0) ||
				!strings.Contains(stderr.String(), tc.diagnostic) {
				t.Fatalf("exit %d, stdout %q, stderr %q", got, stdout.String(), stderr.String())
			}
		})
	}
}
