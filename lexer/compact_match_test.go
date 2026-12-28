package lexer

import (
	"github.com/nutria-lang/nutriac/token"
	"testing"
)

func TestCompactMatchArrowTokens(t *testing.T) {
	ts, err := Scan("arrow.nutria", "-> - > -= -1")
	if err != nil {
		t.Fatal(err)
	}
	want := []token.Kind{"->", "-", ">", "-=", "-", token.Integer, token.EOF}
	if len(ts) != len(want) {
		t.Fatal(ts)
	}
	for i, k := range want {
		if ts[i].Kind != k {
			t.Fatalf("%d: %v", i, ts[i])
		}
	}
	if ts[0].Span() != (token.Span{1, 1, 1, 3}) {
		t.Fatal(ts[0])
	}
}
