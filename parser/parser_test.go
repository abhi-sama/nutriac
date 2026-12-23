package parser

import (
	"strings"
	"testing"

	"github.com/nutria-lang/nutriac/token"
)

func TestNewlinesAndRange(t *testing.T) {
	p, err := Parse("example.nutria", "pkg main\n/* two\nlines */\nfun Main() {\n for i := 1..9..2 {\n  Println(\n    i,\n  )\n }\n}\n")
	if err != nil {
		t.Fatal(err)
	}
	if p.Functions[0].Body[0].Value.Kind != "range" || len(p.Functions[0].Body[0].Value.Args) != 3 {
		t.Fatal("expected an inclusive stepped range")
	}
}
func FuzzParse(f *testing.F) {
	for _, seed := range []string{"pkg main\nfun Work(a: Int, b, _: String) { ret a }", "pkg main\nfun Main() { match r { ok(value) { Println(value) } err(code, _) { Println(code) } } }", "pkg main\nfun Main() { for true { for x := 1..3 { if x == 2 { continue }; break }; break } }", "pkg main\nfun Main() { let d = {}; d[\"q\"] = 1 }", "", "pkg main\nfun Main() { Print(1..4) }", "pkg main\nfun Main( {", "pkg main\nfun Main() { { { } } }", "\xff", "/*\n", "pkg main\nfun Main() { let xs = [ 1,\n2 ] }"} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, src string) {
		if len(src) > 65536 {
			t.Skip()
		}
		p, err := Parse("fuzz.nutria", src)
		if (p == nil) == (err == nil) {
			t.Fatalf("expected exactly one of syntax tree or error; got %v, %v", p, err)
		}
	})
}

func TestCallCloserAtBoundary(t *testing.T) {
	for _, tc := range []struct{ src, want string }{
		{"pkg main\nfun Main() { Println(\n  }", "expected ')' before \"}\""},
		{"pkg main\nfun Main() { Println(1,\n  }", "expected ')' before \"}\""},
		{"pkg main\nfun Main() { Println(Other(1\n  }", "expected ')' before \"}\""},
		{"pkg main\nfun Main() { Println(1", "expected ')' before end of file"},
		{"pkg main\nfun Main() { Println(1; Println(2) }", "expected ')' before \";\""},
		{"pkg main\nfun Main() { Println(1 2) }", "expected ,, found integer"},
	} {
		_, err := Parse("call.nutria", tc.src)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("got %v for %q, want %q", err, tc.src, tc.want)
		}
	}
	if _, err := Parse("call.nutria", "pkg main\nfun Main() {\n  Println(\n    {\n      \"a\": [1, 2],\n    },\n  )\n}\n"); err != nil {
		t.Fatalf("valid multiline call: %v", err)
	}
}

func TestConditionColonHintDoesNotChangeValidConditions(t *testing.T) {
	for _, fragment := range []string{
		"if age : 2 {}",
		"if false {} elseif age : 2 && age < 18 {}",
		"for age : 2 {}",
	} {
		_, err := Parse("condition.nutria", "pkg main\nfun Main() { "+fragment+" }")
		d, ok := err.(*token.Diagnostic)
		if !ok || d.Message != "unexpected ':' in condition" || !strings.Contains(d.Hint, "<, >, <=, >=, ==, or !=") ||
			!d.Range.Valid() || d.Range[3]-d.Range[1] != 1 {
			t.Fatalf("%q gave %v", fragment, err)
		}
	}
	_, err := Parse("condition.nutria", "pkg main\nfun Main() { if true:\n {} }")
	if d, ok := err.(*token.Diagnostic); !ok || !strings.Contains(d.Hint, "open the block") {
		t.Fatalf("completed condition with colon: %v", err)
	}
	for _, op := range []string{"<", ">", "<=", ">=", "==", "!="} {
		src := "pkg main\nfun Main() { if {\"age\": 20}[\"age\"] " + op + " 2 {} }"
		if _, err := Parse("condition.nutria", src); err != nil {
			t.Fatalf("%q: %v", src, err)
		}
	}
}

func TestTupleUnpackingRequiresParentheses(t *testing.T) {
	for _, fragment := range []string{"let min, _ = bounds", "let min, _, max = bounds", "let min, "} {
		_, err := Parse("tuple.nutria", "pkg main\nfun Main() {\n    "+fragment+"\n}\n")
		d, ok := err.(*token.Diagnostic)
		if !ok || d.Code != token.Unexpected || d.At.Line != 3 || d.At.Column != 12 ||
			d.Range != (token.Span{3, 12, 3, 13}) ||
			d.Message != "tuple unpacking requires parentheses around the bindings" ||
			d.Hint != "Use let (a, b) = value." {
			t.Fatalf("%q: got %#v, want tuple diagnostic at comma", fragment, err)
		}
	}
	for _, fragment := range []string{
		"let bounds = (2, 6); let (min, _) = bounds",
		"let min = 2; for i, x := [2] { Println(i, x, min) }",
	} {
		if _, err := Parse("tuple.nutria", "pkg main\nfun Main() { "+fragment+" }"); err != nil {
			t.Fatalf("%q: %v", fragment, err)
		}
	}
	_, err := Parse("tuple.nutria", "pkg main\nfun Main() { let min }")
	if err == nil || !strings.Contains(err.Error(), "expected =, found") {
		t.Fatalf("missing assignment should keep its original diagnostic: %v", err)
	}
}

func TestPropertyDomains(t *testing.T) {
	for _, tt := range []struct {
		input       string
		first, last int64
	}{
		{"2..100", 2, 100},
		{"0..<256", 0, 255},
		{"-1..-256", -1, -256},
		{"-9223372036854775808..-9223372036854775808", -9223372036854775808, -9223372036854775808},
		{"9223372036854775807..9223372036854775807", 9223372036854775807, 9223372036854775807},
	} {
		p, err := Parse("main.nutria", "pkg main\ntest \"range\"(n := "+tt.input+") {}\n")
		if err != nil {
			t.Fatal(err)
		}
		d := p.Tests[0].Domains[0]
		if d.First != tt.first || d.Last != tt.last {
			t.Fatalf("parsed %s as %+v", tt.input, d)
		}
	}
	for _, input := range []string{"0..256", "0..<257", "10..<10", "10..<0", "9223372036854775808..9223372036854775808",
		"-9223372036854775809..0", "-9223372036854775808..9223372036854775807", "limit()..100", "1..100 by 2"} {
		if _, err := Parse("main.nutria", "pkg main\ntest \"range\"(n := "+input+") {}\n"); err == nil {
			t.Fatalf("accepted invalid domain %q", input)
		}
	}
}

func TestReturnIsReservedNotContextual(t *testing.T) {
	for _, src := range []string{
		"pkg main\nfun return() {}",
		"pkg main\nfun Main() { let return = 1 }",
		"pkg main\nrecord R { return: Int }",
	} {
		if _, err := Parse("main.nutria", src); err == nil {
			t.Fatalf("accepted reserved return identifier: %q", src)
		}
	}
}
