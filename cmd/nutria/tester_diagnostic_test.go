package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/nutria-lang/nutriac/token"
)

func TestTesterDiagnosticsAgreeAtCheckAndRun(t *testing.T) {
	for _, tc := range []struct {
		name, decl, body, code string
		marked                 string
		line                   int
	}{
		{"unknown export", "import collections/list\n", "list.Push([], 1)", token.UndefinedName, "Push", 3},
		{"aliased export value", "import collections/list as ls\n", `Println("漢", ls.Prüf)`, token.UndefinedName, "Prüf", 3},
		{"private export", "import collections/list\n", "let f = list.append", token.UndefinedName, "append", 3},
		{"builtin arity", "", "Println(Len())", token.ArgumentCount, "(", 2},
		{"entry arity", "", "ret", token.ArgumentCount, "Main", 2},
		{"unknown override", "rec Point { x }\n", "let p = Point { x: 1 }; let _ = Point { ...p, typo: 2 }", token.UnknownRecordMember, "typo", 3},
		{"duplicate override", "rec Point { x }\n", "let p = Point { x: 1 }; let _ = Point { ...p, x: 2, x: 3 }", token.InvalidRecordFields, "x: 3", 3},
		{"missing required field", "rec Point { x, y }\n", "let _ = Point { x: 1 }", token.InvalidRecordFields, "Point", 3},
		{"builtin type", "", "Println(Len(42))", token.InvalidValueType, "(", 2},
		{"if condition", "", "if 42 {}", token.InvalidValueType, "42", 2},
		{"loop condition", "", "for 42 { break }", token.InvalidValueType, "42", 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			main := "fun Main() { " + tc.body + " }"
			switch tc.name {
			case "entry arity":
				main = "fun Main(n) { ret }"
			}
			path := writeFixture(t, "pkg main\n"+tc.decl+main+"\n")
			column := utf8.RuneCountInString(main[:strings.LastIndex(main, tc.marked)]) + 1
			width := utf8.RuneCountInString(tc.marked)
			switch tc.name {
			case "if condition", "loop condition":
				width = 0
			case "duplicate override":
				width = 1
			}
			want := token.Span{int32(tc.line), int32(column), int32(tc.line), int32(column + width)}
			for _, check := range []bool{true, false} {
				args := []string{"--diagnostic-format=json"}
				if check {
					args = append(args, "--check")
				}
				var out, stderr bytes.Buffer
				if status := runCLI(append(args, path), &out, &stderr); status != 1 {
					t.Fatalf("check=%t exit %d, stdout %q, stderr %q", check, status, out.String(), stderr.String())
				}
				// Preflight can highlight the exact argument; runtime retains its original call-site span.
				want := want
				if check && tc.name == "builtin type" {
					want[1]++
					want[3] += 2
				}
				var d wireDiagnostic
				if err := json.Unmarshal(stderr.Bytes(), &d); err != nil || d.Code != tc.code || d.Span == nil || *d.Span != want {
					t.Fatalf("check=%t got %q, want %s at %v", check, stderr.String(), tc.code, want)
				}
			}
		})
	}
}

func TestBuiltinArityCheckerDoesNotGuessThroughShadowingOrAliases(t *testing.T) {
	for _, src := range []string{
		"fun Len() { ret 3 }\nfun Main() { Println(Len()) }",
		"fun Main() { let Len = fun() { ret 3 }; Println(Len()) }",
		"fun Main() { let f = Len; Println(f()) }",
	} {
		path := writeFixture(t, "pkg main\n"+src+"\n")
		var out, stderr bytes.Buffer
		if status := runCLI([]string{"--check", path}, &out, &stderr); status != 0 {
			t.Fatalf("unexpected diagnostic for %q: %s", src, stderr.String())
		}
	}
}
