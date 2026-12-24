package parser

import (
	"testing"

	"github.com/nutria-lang/nutriac/lexer"
	"github.com/nutria-lang/nutriac/token"
)

func TestElseIfNamesElseif(t *testing.T) {
	const hint = `Use "elseif" instead of "else if".`
	for _, fragment := range []string{
		"if a {} else if b {}",
		"if a {} elseif b {} else if c {}",
		"if a {\n}\nelse\nif b {}",
		"let f = fun() { if a {} else if b {} }",
		"for a { if a {} else if b {} }",
		"if a { if b {} else if c {} }",
	} {
		src := "pkg main\nfun Main() { " + fragment + " }"
		_, err := Parse("else.nutria", src)
		d, ok := err.(*token.Diagnostic)
		if !ok || d.Code != token.Unexpected || d.Message != "expected {, found if" || d.Hint != hint ||
			!d.Range.Valid() || d.Range[0] != d.Range[2] || d.Range[3]-d.Range[1] != 2 {
			t.Fatalf("%q: %#v", fragment, err)
		}
		// The formatter parses through Layout.
		tokens, err := lexer.Scan("else.nutria", src)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = Layout(tokens); err == nil || err.(*token.Diagnostic).Hint != hint {
			t.Fatalf("%q: layout %v", fragment, err)
		}
	}
	_, incomplete, err := ParseREPLSubmission("else.nutria", "fun F(a) { if a {} else if a {} }")
	if d, ok := err.(*token.Diagnostic); incomplete || !ok || d.Hint != hint {
		t.Fatalf("REPL: incomplete %v, %v", incomplete, err)
	}
}

func TestElseDiagnosticsForOtherTokensAreUnchanged(t *testing.T) {
	for fragment, message := range map[string]string{
		"if a {} else b {}":                     "expected {, found identifier",
		"if a {} else for b {}":                 "expected {, found for",
		"if a {} else match b {}":               "expected {, found match",
		"if a {} else elseif b {}":              "expected {, found elseif",
		"match a { case 1 {} else if a {} }":    "expected {, found if",
		"match a { case 1 {} else {} if a {} }": "else must be the last arm of a value/type match",
	} {
		_, err := Parse("else.nutria", "pkg main\nfun Main() { "+fragment+" }")
		d, ok := err.(*token.Diagnostic)
		if !ok || d.Message != message || d.Hint != "" {
			t.Errorf("%q: %#v", fragment, err)
		}
	}
	for _, fragment := range []string{
		"if a {} elseif b {} else {}",
		"if a {} else { if b {} }",
		"if a {}\nelse\n{}",
		"if a {}\nif b {}",
		"match a { case Int(n) if n > 0 {} else { if c {} } }",
	} {
		if _, err := Parse("else.nutria", "pkg main\nfun Main() { "+fragment+" }"); err != nil {
			t.Errorf("%q: %v", fragment, err)
		}
	}
}
