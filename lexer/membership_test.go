package lexer

import (
	"github.com/nutria-lang/nutriac/token"
	"testing"
)

func TestMembershipTokens(t *testing.T) {
	ts, err := Scan("member.nutria", "in !in ! in !index !in2 !in_ !inα inner")
	if err != nil {
		t.Fatal(err)
	}
	want := []token.Kind{token.Identifier, "!", token.Identifier, "!", token.Identifier, "!", token.Identifier, "!", token.Identifier, "!", token.Identifier, "!", token.Identifier, token.Identifier, token.EOF}
	if len(ts) != len(want) {
		t.Fatalf("%v", ts)
	}
	for i, k := range want {
		if ts[i].Kind != k {
			t.Fatalf("position %d: got %v want %v", i, ts[i], k)
		}
	}
}
