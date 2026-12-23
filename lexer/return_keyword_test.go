package lexer

import (
	"github.com/nutria-lang/nutriac/token"
	"testing"
)

func TestReturnKeywordsAndIdentifierBoundaries(t *testing.T) {
	tokens, err := Scan("main.nutria", "ret return returns return_ Return \"return ret\"")
	if err != nil {
		t.Fatal(err)
	}
	want := []token.Kind{"ret", "return", token.Identifier, token.Identifier, token.Identifier, token.String, token.EOF}
	if len(tokens) != len(want) {
		t.Fatalf("tokens: %v", tokens)
	}
	for i, k := range want {
		if tokens[i].Kind != k {
			t.Fatalf("token %d: %v, want %v", i, tokens[i], k)
		}
	}
	if tokens[0].Span() != token.WordSpan(tokens[0].At, "ret") || tokens[1].Span() != token.WordSpan(tokens[1].At, "return") || tokens[5].Text != "return ret" {
		t.Fatalf("unexpected source spans or string value: %v", tokens)
	}
}
