package parser

import (
	"strings"
	"testing"

	"github.com/nutria-lang/nutriac/token"
)

func TestCompactMatchArms(t *testing.T) {
	src := `pkg main
fun Main() {
    let x = 0
    match x {
        case 0 -> x += 1
        case Int(n) if n < 0 -> Println(
           n,
        )
        case 2 { x = 7 }
        else -> Println(x)
    }
    match r { ok(n) -> Println(n); err(code, message) -> Println(message) }
    match (x, 1) { case (_, 1) -> x = 9; else -> Println(x) }
    for i := 0..1 { match i { case 0 -> continue; else -> break } }
}`
	p, err := Parse("compact.nutria", src)
	if err != nil {
		t.Fatal(err)
	}
	body := p.Functions[0].Body
	if len(body[1].Cases) != 3 || body[1].Cases[0].Body[0].Kind != "assign" || body[1].Cases[1].Body[0].Kind != "expr" || body[1].Else[0].Kind != "expr" || len(body[2].Match.Success.Body) != 1 || len(body[2].Match.Failure.Body) != 1 {
		t.Fatal("compact arms did not lower to ordinary bodies")
	}
}

func TestCompactMatchErrors(t *testing.T) {
	for _, tc := range []struct{ arms, want string }{
		{"case 0 ->\n Println(1)\nelse {}", "final arm header line"},
		{"case 0\n -> Println(1)\nelse {}", "final arm header line"},
		{"case 0 -> /*\n break */ Println(1)\nelse {}", "final arm header line"},
		{"case 0 -> let x = 1\nelse {}", "one simple statement"},
		{"case 0 -> { Println(1) }; else {}", "one simple statement"},
		{"case 0 -> if true { Println(1) }; else {}", "one simple statement"},
		{"case 0 -> for true { break }; else {}", "one simple statement"},
		{"case 0 -> match 1 { else {} }; else {}", "one simple statement"},
		{"case 0 -> 1; else {}", "one simple statement"},
		{"case 0 -> Println(1); Println(2); else {}", "requires a final else"},
		{"case 0 -> Println(1) else {}", "expected a newline or semicolon"},
		{"case 0 - > Println(1); else {}", "expected {"},
		{"case 0 -> break; else {}", "must be inside a loop"},
		{"case 0 -> continue; else {}", "must be inside a loop"},
		{"ok(n) -> Println(n)", "requires both ok"},
		{"ok(n) -> Println(n); else -> Println(0)", "cannot mix Result"},
		{"else -> Println(0); case 1 -> Println(1)", "else must be the last"},
	} {
		t.Run(tc.arms, func(t *testing.T) {
			_, err := Parse("compact.nutria", "pkg main\nfun Main(){ match x {"+tc.arms+"} }")
			if d, ok := err.(*token.Diagnostic); !ok || !strings.Contains(d.Message, tc.want) {
				t.Fatalf("want %q, got %v", tc.want, err)
			}
		})
	}
	if _, err := Parse("compact.nutria", "pkg main\nfun Main(){ Println(1 -> 2) }"); err == nil {
		t.Fatal("arrow outside arm")
	}
}
