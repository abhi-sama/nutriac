package compiler

import (
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/nutria-lang/nutriac/token"
)

func TestImplicitResultDiscard(t *testing.T) {
	const imports = "pkg main\nimport strconv\n"
	for _, tt := range []struct {
		name, setup, expression, extra, output string
	}{
		{"failed", "", `strconv.TryParseInt("bad")`, "", ""},
		{"successful", "", `strconv.TryParseInt("42")`, "", ""},
		{"wrapper", "", `Parse("bad")`, `fun Parse(input: String) Result { Println("once"); ret strconv.TryParseInt(input) }`, "once\n"},
		{"function alias", "let parse = Parse\n    ", `parse("42")`, `fun Parse(input) { ret strconv.TryParseInt(input) }`, ""},
		{"bound value", `let parsed = strconv.TryParseInt("42")` + "\n    ", "parsed", "", ""},
		{"grouped value", "", `(strconv.TryParseInt("42"))`, "", ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			body := imports + "fun Main() {\n    " + tt.setup + tt.expression + "\n    Println(\"unreachable\")\n}\n" + tt.extra + "\n"
			file := source(t, t.TempDir(), "main.nutria", body)
			if got := Check(file, nil).Diagnostics; len(got) != 0 {
				t.Fatalf("--check should not reject runtime discards: %v", got)
			}
			var out bytes.Buffer
			err := RunWithOptions(file, &out, RunOptions{IncludeSource: true})
			var d *token.Diagnostic
			line := 4 + strings.Count(tt.setup, "\n")
			want := token.Span{int32(line), 5, int32(line), int32(5 + len(tt.expression))}
			if !errors.As(err, &d) || d.Code != token.DiscardedResult || d.Range != want || d.At.Line != line || d.At.Column != 5 ||
				d.SourceLine != "    "+tt.expression || d.Message != "Result discarded implicitly" || !strings.Contains(d.Hint, "let _ =") ||
				out.String() != tt.output {
				t.Fatalf("got %#v (error %v), output %q; want diagnostic at %v, output %q", d, err, out.String(), want, tt.output)
			}
		})
	}
}

func TestExplicitResultDiscardAndOrdinaryStatements(t *testing.T) {
	const src = `pkg main
import (strconv, collections/list)
fun Main() {
    for s := ["42", "bad"] {
        let _ = Parse(s)
        _ = Parse(s)
    }
    let xs = []
    list.Append(xs, 9)
    Len(xs)
    42
    Println(Len(xs))
}
fun Parse(s) Result { ret strconv.TryParseInt(s) }
`
	file := source(t, t.TempDir(), "main.nutria", src)
	var out bytes.Buffer
	if err := Run(file, &out); err != nil || out.String() != "1\n" {
		t.Fatalf("got output %q, error %v; want 1 and success", out.String(), err)
	}
}

func TestResultDiscardInsideTestBody(t *testing.T) {
	file := source(t, t.TempDir(), "main.nutria", `pkg main
import strconv
fun Main() {}
test "implicit" { strconv.TryParseInt("bad") }
test "explicit" { let _ = strconv.TryParseInt("bad") }
`)
	var d *token.Diagnostic
	if err := RunTest(file, "implicit", io.Discard); !errors.As(err, &d) || d.Code != token.DiscardedResult {
		t.Fatalf("implicit discard test error = %v", err)
	}
	if err := RunTest(file, "explicit", io.Discard); err != nil {
		t.Fatalf("explicit discard test error = %v", err)
	}
}

func TestResultAtREPLPromptIsDisplayedNotDiscarded(t *testing.T) {
	var out bytes.Buffer
	repl, err := NewREPL(t.TempDir(), &out)
	if err != nil {
		t.Fatal(err)
	}
	for _, stmt := range []string{"import strconv", `strconv.TryParseInt("bad")`, `strconv.TryParseInt("1")`, `let _ = strconv.TryParseInt("bad")`, `_ = strconv.TryParseInt("1")`} {
		if err := repl.Eval(stmt); err != nil {
			t.Fatalf("%s: %v", stmt, err)
		}
	}
	if got := out.String(); got != "<result error: invalid_integer>\n<result ok>\n" {
		t.Fatalf("REPL printed %q", got)
	}
}
