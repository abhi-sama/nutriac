package compiler

import (
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/nutria-lang/nutriac/token"
)

func TestTextSplitLiteral(t *testing.T) {
	path := source(t, t.TempDir(), "main.nutria", `pkg main
import (io/text, enc/json, collections/list)
fun Main() {
    let first = text.Split("|a||b|", "|")
    let second = text.Split("|a||b|", "|")
    list.Append(first, "extra")
    Println(json.Dumps(second))
    Println(json.Dumps(text.Split("aaa", "aa")))
    Println(json.Dumps(text.Split("a🐍b🐍", "🐍")))
    Println(json.Dumps(text.Split("1.*2", ".*")))
    Println(json.Dumps(text.Split(" no match ", "|")))
    Println(json.Dumps(text.Split("", "|")))
    Println(Len(text.Split(text.Repeat("|", 16383), "|")))
    Println(Len(text.Split(text.Repeat("a", 1048576), "|")[0]))
}
`)
	var out bytes.Buffer
	if err := Run(path, &out); err != nil {
		t.Fatal(err)
	}
	const want = "[\"\",\"a\",\"\",\"b\",\"\"]\n[\"\",\"a\"]\n[\"a\",\"b\",\"\"]\n[\"1\",\"2\"]\n[\" no match \"]\n[\"\"]\n16384\n1048576\n"
	if out.String() != want {
		t.Fatalf("got %q, want %q", out.String(), want)
	}
}

func TestTextSplitDiagnostics(t *testing.T) {
	for _, tc := range []struct{ call, want string }{
		{`text.Split("abc")`, "expected two Strings"},
		{`text.Split(9, "|")`, "expected two Strings"},
		{`text.Split("abc", true)`, "expected two Strings"},
		{`text.Split("café", "")`, "separator must not be empty"},
		{`text.Split("", "")`, "separator must not be empty"},
		{`text.Split(text.Repeat("|", 16384), "|")`, "exceeds 16,384 fields"},
	} {
		t.Run(tc.call, func(t *testing.T) {
			path := source(t, t.TempDir(), "main.nutria", "pkg main\nimport io/text\nfun Main() {\n    "+tc.call+"\n}\n")
			var diag *token.Diagnostic
			if err := Run(path, io.Discard); !errors.As(err, &diag) || diag.Code != token.InvalidSplit ||
				diag.At.Line != 4 || !strings.Contains(diag.Message, tc.want) {
				t.Fatalf("unexpected diagnostic: %v", err)
			}
		})
	}
}

func TestTextSplitBoundAndMetering(t *testing.T) {
	at := token.Pos{File: "main.nutria", Line: 4, Column: 5}
	for _, args := range [][]any{
		{strings.Repeat("x", sourceLimit+1), "|"},
		{"x", strings.Repeat("|", sourceLimit+1)},
	} {
		func() {
			m := machine{}
			defer func() {
				d, _ := recover().(*token.Diagnostic)
				if d == nil || d.Code != token.InvalidSplit || d.At != at || !strings.Contains(d.Message, "at most 1 MiB") {
					t.Errorf("unexpected diagnostic: %+v", d)
				}
			}()
			m.splitText(at, args)
		}()
	}
	m := machine{}
	got := m.splitText(at, []any{strings.Repeat("a|", 100), "|"}).(*list)
	if len(got.boxed) != 101 || m.steps != 115 {
		t.Fatalf("got %d fields and %d steps", len(got.boxed), m.steps)
	}
}
