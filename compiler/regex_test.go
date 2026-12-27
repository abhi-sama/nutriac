package compiler

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"

	"github.com/nutria-lang/nutriac/token"
)

func TestRegexFindFirst(t *testing.T) {
	filename := source(t, t.TempDir(), "main.nutria", "pkg main\n"+
		"import (regex, core/result)\n"+
		"fun Main() {\n"+
		"    let p = result.Value(regex.TryCompile(\"(?P<word>é🙂)(?:-([0-9]*))?\"))\n"+
		"    let hit = regex.FindFirst(p, \"中é🙂 and é🙂-12\")\n"+
		"    Println(regex.Match(p, \"xé🙂\"), regex.Match(p, \"x\"))\n"+
		"    Println(hit[\"found\"], hit[\"text\"], hit[\"groups\"][0][\"text\"], hit[\"groups\"][0][\"name\"])\n"+
		"    Println(hit[\"groups\"][1][\"matched\"], regex.FindFirst(p, \"é🙂-\")[\"groups\"][1][\"matched\"])\n"+
		"    Println(regex.FindFirst(p, \"x\")[\"found\"], regex.FindFirst(regex.Compile(\"^\"), \"x\")[\"found\"])\n"+
		"    Println(p)\n"+
		"}\n")
	var out bytes.Buffer
	const want = "true false\ntrue é🙂 é🙂 word\nfalse true\nfalse true\n<compiled regex>\n"
	if err := Run(filename, &out); err != nil || out.String() != want {
		t.Fatalf("got %q, %v; want %q", out.String(), err, want)
	}
}

func TestRegexCheckLiteralWithOverlay(t *testing.T) {
	root := t.TempDir()
	entry := source(t, root, "main.nutria", "pkg main\nimport (regex as rx, local as helper)\n"+
		"fun Main() { rx.Compile(\"a+\"); rx.TryCompile(\"[\"); helper.Compile(\"[\") }\n"+
		"fun throughVariable(pattern) { rx.Compile(pattern) }\n"+
		"fun recoverBadLiteral() { rx.TryCompile(\"[\") }\n")
	source(t, root, "local/lib.nutria", "pkg local\nfun Compile(p) { ret p }\n")
	imported := source(t, root, "extra.nutria", "pkg main\nimport regex\nfun extra() { regex.Compile(\"é+\") }\n")
	if diagnostics := Check(entry, nil).Diagnostics; len(diagnostics) != 0 {
		t.Fatalf("unexpected diagnostics: %v", diagnostics)
	}
	edit := "pkg main\nimport regex as rx\nfun extra() { Println(\"🙂\", rx.Compile(\"[\")); rx.Compile(\"(\") }\n"
	diagnostics := Check(entry, map[string]string{imported: edit}).Diagnostics
	if len(diagnostics) != 2 {
		t.Fatalf("expected two malformed literals, got %v", diagnostics)
	}
	for i, d := range diagnostics {
		fragment := []string{"\"[\"", "\"(\""}[i]
		prefix := strings.Split(strings.Split(edit, "\n")[2], fragment)[0]
		col := int32(len([]rune(prefix)) + 1)
		if d.Code != token.InvalidRegex || d.Range != (token.Span{3, col, 3, col + 3}) || !strings.HasSuffix(d.At.File, "extra.nutria") {
			t.Fatalf("wrong diagnostic for %s: %#v", fragment, d)
		}
	}
}

func TestRegexCompileFailures(t *testing.T) {
	for _, tc := range []struct{ code, contains string }{
		{"regex.Compile(p)", "missing closing"},
		{"regex.TryCompile(1)", "expects a String"},
		{"regex.Match(p, \"x\")", "expects a compiled pattern"},
		{"regex.FindFirst(regex.Compile(\".\"), 1)", "expects a String"},
		{"regex.TryCompile(" + fmt.Sprintf("%q", strings.Repeat("a", regexPatternLimit+1)) + ")", "4096-byte"},
		{"regex.TryCompile(\"(?:abcde){1000}\")", "complexity"},
		{"regex.TryCompile(" + fmt.Sprintf("%q", strings.Repeat("(a)", regexGroupLimit+1)) + ")", "64-capture"},
	} {
		t.Run(tc.contains, func(t *testing.T) {
			filename := source(t, t.TempDir(), "main.nutria", "pkg main\nimport regex\nfun Main() { let p = \"[\"; "+tc.code+" }\n")
			var d *token.Diagnostic
			if err := Run(filename, io.Discard); !errors.As(err, &d) || d.Code != token.InvalidRegex ||
				d.At.Line != 3 || !strings.Contains(d.Message, tc.contains) {
				t.Fatalf("expected call-site %s diagnostic, got %v", tc.contains, err)
			}
		})
	}
}

func TestRegexSearchWorkIsBounded(t *testing.T) {
	repl, err := NewREPL(t.TempDir(), io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	for _, setup := range []string{
		"import regex", "import io/text",
		"let haystack = text.Repeat(\"a\", 1048576)",
	} {
		if err := repl.Eval(setup); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct{ src, want string }{
		{"regex.FindFirst(regex.Compile(\"(a+)\"), haystack)", "captured text exceeds"},
		{"regex.Match(regex.Compile(\"a{128}\"), haystack)", "execution step limit"},
	} {
		if err := repl.Eval(tc.src); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("%s: wanted %q, got %v", tc.src, tc.want, err)
		}
	}
}

func TestRegexFindFirstResultIsolation(t *testing.T) {
	at := token.Pos{}
	m := machine{}
	pattern := regexCompile("regex.Compile", false)(&m, at, []any{"^(?P<prefix>ERR)(?::(?P<detail>[0-9]*))?$"})
	find := regexSearch("regex.FindFirst", true)
	first := find(&m, at, []any{pattern, "ERR"}).(*ordered)
	groups := first.items["groups"].(*list)
	firstGroup, optionalGroup := groups.boxed[0].(*ordered), groups.boxed[1].(*ordered)
	if fmt.Sprint(first.keys) != "[found text groups]" ||
		fmt.Sprint(firstGroup.keys) != "[name matched text]" ||
		fmt.Sprint(optionalGroup.keys) != "[name matched text]" ||
		firstGroup.items["name"] != "prefix" || firstGroup.items["text"] != "ERR" ||
		optionalGroup.items["name"] != "detail" || optionalGroup.items["matched"] != false {
		t.Fatalf("wrong field order or captures: %v %v %v", first.keys, firstGroup.items, optionalGroup.items)
	}
	// Mutating one returned result must not touch another result, its
	// dictionaries, or the compiled regex. Preserve insertion order too.
	first.put("found", false)
	firstGroup.put("text", "changed")
	firstGroup.put("extra", true)
	groups.boxed[1] = nil
	second := find(&m, at, []any{pattern, "ERR:"}).(*ordered)
	secondGroups := second.items["groups"].(*list)
	a, b := secondGroups.boxed[0].(*ordered), secondGroups.boxed[1].(*ordered)
	if second.items["found"] != true || fmt.Sprint(a.keys) != "[name matched text]" ||
		a.items["text"] != "ERR" || b.items["matched"] != true || b.items["text"] != "" {
		t.Fatalf("changed result leaked into another match: %v %v %v", second.items, a.items, b.items)
	}
	miss := find(&m, at, []any{pattern, "OK"}).(*ordered)
	if fmt.Sprint(miss.keys) != "[found text groups]" || miss.items["found"] != false ||
		miss.items["text"] != "" || len(miss.items["groups"].(*list).boxed) != 0 {
		t.Fatalf("wrong result for miss: %v", miss.items)
	}
}

func BenchmarkRegexFindFirst(b *testing.B) {
	m := machine{}
	at := token.Pos{}
	pattern := regexCompile("regex.Compile", false)(&m, at, []any{"ERR-(?P<id>[0-9]+)"})
	run := benchRunner(b, "pkg main\nimport regex\nfun Work(p, s) { ret regex.FindFirst(p, s) }\n")
	for _, tc := range []struct {
		name, text string
		found      bool
	}{
		{"NamedGroup", "2026-12-09 INFO retry ERR-42 then ERR-99", true},
		{"NoMatch", "2026-12-09 INFO request succeeded", false},
	} {
		b.Run(tc.name, func(b *testing.B) {
			args := []any{pattern, tc.text}
			var last *ordered
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				last = run(args...).(*ordered)
			}
			b.StopTimer()
			if last.items["found"] != tc.found {
				b.Fatalf("wrong match result: %v", last.items)
			}
		})
	}
}
