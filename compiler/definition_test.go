package compiler

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/nutria-lang/nutriac/token"
)

func occurrence(t *testing.T, src, line, word string) token.Point {
	t.Helper()
	for i, text := range strings.Split(src, "\n") {
		if strings.Contains(text, line) {
			// By default use the final occurrence so e.g. "x = x" can
			// distinguish its write and read with a shorter needle.
			start := strings.LastIndex(text, word)
			if start < 0 {
				t.Fatalf("%q missing word %q", text, word)
			}
			return token.Point{Line: int32(i + 1), Column: int32(utf8.RuneCountInString(text[:start]) + 1)}
		}
	}
	t.Fatalf("no line containing %q", line)
	return token.Point{}
}

func TestFindDefinitionBindingsAndModules(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	const main = `pkg main
import (data/report as r, enc/json)
fun Main() {
    let total = Sibling(1)
    total = 2
    for item := [1] {
        Println(item, total)
    }
    match json.TryLoad("missing.json") {
        ok(value) { Println(value) }
        err(code, message) { Println(code, message) }
    }
    let mapping = {"field": 1}
    Println(mapping["field"])
    Println("😀", r.Réport(total))
    Println(r.private())
    Println(unknown)
    text = 99
    Println(1 / 0)
}
`
	const sibling = `pkg main
fun Sibling(input: Int) {
    ret input
}
`
	const report = "pkg report\nfun Réport(total: Int) { ret total }\nfun private(){ ret 0 }\n"
	const saved = "pkg report\nfun Réport(old) { ret old }\nfun private(){ ret 0 }\n"
	entry := source(t, root, "main.nutria", "pkg main\nfun Main() { Println(0) }\n")
	other := source(t, root, "sibling.nutria", sibling)
	imported := source(t, root, "data/report/report.nutria", saved)
	source(t, root, "broken.nutria", "pkg main\nfun Broken(")
	source(t, root, "data/report/broken.nutria", "pkg report\nfun Broken(")
	moved := "\n\n" + report
	overlay := map[string]string{entry: main, imported: moved}
	cases := []struct {
		line, name, targetLine, file, body string
	}{
		{"Sibling(1)", "Sibling", "fun Sibling", other, sibling},
		{"total = 2", "total", "let total", entry, main},
		{"Println(item, total)", "item", "for item", entry, main},
		{"Println(item, total)", "total", "let total", entry, main},
		{"Println(value)", "value", "ok(value)", entry, main},
		{"Println(code, message)", "code", "err(code", entry, main},
		{"Println(code, message)", "message", "err(code", entry, main},
		{"r.Réport(total)", "Réport", "fun Réport", imported, moved},
		{"mapping[", "mapping", "let mapping", entry, main},
	}
	for _, c := range cases {
		t.Run(c.name+"/"+c.line, func(t *testing.T) {
			at := occurrence(t, main, c.line, c.name)
			target := occurrence(t, c.body, c.targetLine, c.name)
			// Inline match arms contain another reference after the declaration.
			if c.name == "value" || c.name == "code" || c.name == "message" {
				line := strings.Split(c.body, "\n")[target.Line-1]
				target.Column = int32(strings.Index(line, c.name) + 1)
			}
			got := FindDefinition(entry, overlay, entry, at)
			wantSpan := token.WordSpan(token.Pos{File: c.file, Line: int(target.Line), Column: int(target.Column)}, c.name)
			if got == nil || got.File != c.file || got.Range != wantSpan || got.Source != c.body {
				t.Fatalf("definition = %+v, want %s %v", got, filepath.Base(c.file), wantSpan)
			}
		})
	}
	got := FindDefinition(entry, overlay, other, occurrence(t, sibling, "ret input", "input"))
	if got == nil || got.Range != (token.Span{2, 13, 2, 18}) {
		t.Fatalf("parameter declaration = %+v", got)
	}
	for _, c := range []struct{ line, name string }{
		{"r.private()", "private"}, {"Println(unknown)", "unknown"}, {"text = 99", "text"},
		{"mapping[", "field"}, {"Main()", "Main"}, {"json.TryLoad", "TryLoad"}, {"unknown)", "Println"},
	} {
		if got := FindDefinition(entry, overlay, entry, occurrence(t, main, c.line, c.name)); got != nil {
			t.Fatalf("%s should not resolve: %+v", c.line, got)
		}
	}
	for _, tc := range []struct{ line, name, signature string }{
		{"Sibling(1)", "Sibling", "fun Sibling(input: Int)"},
		{"r.Réport(total)", "Réport", "fun Réport(total: Int)"},
		{"total = 2", "total", ""},
		{"r.private()", "private", ""},
		{"Println(unknown)", "unknown", ""},
		{"json.TryLoad", "TryLoad", ""},
		{"unknown)", "Println", ""},
	} {
		at := occurrence(t, main, tc.line, tc.name)
		got := FindFunctionHover(entry, overlay, entry, at)
		if tc.signature == "" {
			if got != nil {
				t.Errorf("hover for %s = %+v, want none", tc.name, got)
			}
		} else {
			want := &FunctionHover{tc.signature, token.WordSpan(token.Pos{File: entry, Line: int(at.Line), Column: int(at.Column)}, tc.name)}
			if got == nil || *got != *want {
				t.Errorf("hover for %s = %+v, want %+v", tc.name, got, want)
			}
		}
	}
	overlay[imported] = "pkg report\nfun Réport("
	if got := FindDefinition(entry, overlay, entry, occurrence(t, main, "r.Réport", "Réport")); got != nil {
		t.Fatalf("used stale saved target: %+v", got)
	}
	data, err := os.ReadFile(imported)
	if err != nil || string(data) != saved {
		t.Fatal("definition resolution changed disk")
	}
}

func TestFindDefinitionDoesNotGuessAmbiguousSymbols(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	const main = `pkg main
import one as dep
import two as dep
fun Main() {
    let n = 1
    if true {
        let n = 2
        Println("ambiguous", n)
    }
    Println("unambiguous", n)
    Println(Duplicate())
    Println(dep.Helper())
    let dep = {"Helper": Duplicate}
    dep.Helper()
}
fun AmbiguousParam(a, a) { Println(a) }
fun Duplicate() { ret 0 }
`
	entry := source(t, root, "main.nutria", main)
	source(t, root, "dup.nutria", "pkg main\nfun Duplicate() { ret 1 }\n")
	source(t, root, "one/main.nutria", "pkg one\nfun Helper() { ret 1 }\n")
	source(t, root, "two/main.nutria", "pkg two\nfun Helper() { ret 2 }\n")
	for _, c := range []struct{ line, name string }{
		{`"ambiguous"`, "n"}, {"Println(Duplicate())", "Duplicate"}, {"Println(dep.Helper())", "Helper"},
		{"    dep.Helper()", "Helper"}, {"AmbiguousParam", "a"},
	} {
		if got := FindDefinition(entry, nil, entry, occurrence(t, main, c.line, c.name)); got != nil {
			t.Fatalf("guessed %s: %+v", c.line, got)
		}
	}
	if got := FindDefinition(entry, nil, entry, occurrence(t, main, `"unambiguous"`, "n")); got == nil || got.Range != (token.Span{5, 9, 5, 10}) {
		t.Fatalf("invalid binding leaked out of scope: %+v", got)
	}
}

func TestFindRecordMemberDefinitionAndHover(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	entry := source(t, root, "main.nutria", "pkg main\nfun Main() {}")
	dep := source(t, root, "models/models.nutria", "pkg models\nrec Old {}")
	const model = `pkg models
rec Child { age: Int }
rec Widget { child: Child }
Widget::Get(self, n: Int) Child { ret self.child }
Widget::private(self) Int { ret 0 }
fun New() Widget { ret Widget { child: Child { age: 0 } } }`
	const main = `pkg main
import (models as m, datetime as dt)
fun Keep(t: dt.Timestamp) dt.Timestamp { ret t }
fun Main() {
    let w = m.New()
    Println(w.Get(1).age)
    Println(w.child.age)
    Println(w.private())
    let unknown = [w]
    Println(unknown[0].Get(1))
    Println(Keep(dt.Now()))
    w = unknown
    Println(w.Get(0))
}`
	overlay := map[string]string{entry: main, dep: model}
	for _, tc := range []struct{ line, member, declaration string }{
		{"w.Get(1).age", "Get", "Widget::Get"},
		{"w.Get(1).age", "age", "rec Child"},
		{"w.child.age", "child", "rec Widget"},
	} {
		at := occurrence(t, main, tc.line, tc.member)
		got := FindDefinition(entry, overlay, entry, at)
		want := occurrence(t, model, tc.declaration, tc.member)
		if got == nil || got.File != dep || got.Range != token.WordSpan(token.Pos{File: dep, Line: int(want.Line), Column: int(want.Column)}, tc.member) {
			t.Fatalf("%s: definition = %+v, want %v", tc.line, got, want)
		}
	}
	at := occurrence(t, main, "w.Get(1).age", "Get")
	hover := FindFunctionHover(entry, overlay, entry, at)
	if hover == nil || hover.Signature != "fun Widget::Get(self, n: Int) Child" {
		t.Fatalf("method hover = %+v", hover)
	}
	at = occurrence(t, main, "Keep(dt.Now())", "Keep")
	hover = FindFunctionHover(entry, overlay, entry, at)
	if hover == nil || hover.Signature != "fun Keep(t: dt.Timestamp) dt.Timestamp" {
		t.Fatalf("timestamp hover = %+v", hover)
	}
	for _, tc := range []struct{ line, member string }{
		{"w.private()", "private"},
		{"unknown[0].Get(1)", "Get"},
		{"w.Get(0)", "Get"},
	} {
		at := occurrence(t, main, tc.line, tc.member)
		if got := FindDefinition(entry, overlay, entry, at); got != nil {
			t.Errorf("unsafe definition: %+v", got)
		}
		if got := FindFunctionHover(entry, overlay, entry, at); got != nil {
			t.Errorf("unsafe hover: %+v", got)
		}
	}
	at = occurrence(t, main, "w.Get(1).age", "Get")
	overlay[dep] = model + "\nWidget::Get(self) Child { ret self.child }"
	if got := FindDefinition(entry, overlay, entry, at); got != nil {
		t.Fatalf("duplicate method definition: %+v", got)
	}
}
