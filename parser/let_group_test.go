package parser

import (
	"strings"
	"testing"
)

func TestGroupedLetParser(t *testing.T) {
	p, err := Parse("group.nutria", `pkg main
fun Main() {
    let (
        a = 1
        b = a + 2
    )
    let (
        c,
        _,
    ) = (a, b)
    Println(c)
}
`)
	if err != nil {
		t.Fatal(err)
	}
	body := p.Functions[0].Body
	if len(body) != 4 ||
		body[0].Kind != "let" || body[0].Names[0].Text != "a" || body[0].At.Line != 4 ||
		body[1].Kind != "let" || body[1].Names[0].Text != "b" || body[1].At.Line != 5 ||
		body[2].Kind != "letTuple" || len(body[2].Names) != 2 || body[2].Names[1].Text != "_" {
		t.Fatalf("unexpected statements: %+v", body)
	}
}

func TestGroupedLetRejectsInvalidEntries(t *testing.T) {
	for _, tc := range []struct{ contents, want string }{
		{"a = 1, b = 2", "newline between grouped let bindings"},
		{"a = 1; b = 2", "newline between grouped let bindings"},
		{"a = 1 b = 2", "newline between grouped let bindings"},
		{"a = 1\nb", "expected ="},
		{"a = 1\n(b, c) = (2, 3)", "expected identifier"},
		{"a = 1\nlet b = 2", "expected identifier"},
	} {
		t.Run(tc.contents, func(t *testing.T) {
			_, err := Parse("invalid.nutria", "pkg main\nfun Main() {\nlet (\n"+tc.contents+"\n)\n}\n")
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v, want %q", err, tc.want)
			}
		})
	}
}

func TestGroupedLetDoesNotExtendREPL(t *testing.T) {
	if _, _, err := ParseREPLLine("repl", "let (a = 1)"); err == nil {
		t.Fatal("REPL unexpectedly accepted a declaration group")
	}
	stmt, _, err := ParseREPLLine("repl", "let (a, b) = (1, 2)")
	if err != nil || stmt.Kind != "letTuple" {
		t.Fatalf("REPL tuple binding changed: %+v, %v", stmt, err)
	}
}
