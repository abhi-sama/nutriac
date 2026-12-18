package lexer

import (
	"errors"
	"testing"

	"github.com/nutria-lang/nutriac/token"
)

func TestStringByteEscapesDecodeAsUTF8(t *testing.T) {
	for _, tc := range []struct{ source, value string }{
		{`"\xc3\xa9"`, "é"},
		{`"\303\251"`, "é"},
		{`"\xc3\251"`, "é"},
		{`"\xf0\x9f\xa6\xa6"`, "🦦"},
		{`"\x00\101"`, "\x00A"},
		{`"\xef\xbf\xbd"`, "�"},
		{`"\uFFFD"`, "�"},
		{`"\\xff"`, `\xff`},
		{`"é\n"`, "é\n"},
	} {
		t.Run(tc.source, func(t *testing.T) {
			tokens, pieces, err := ScanLayout("main.nutria", tc.source)
			if err != nil || len(tokens) != 2 || tokens[0].Kind != token.String || tokens[0].Text != tc.value {
				t.Fatalf("got tokens %v, err %v; want string %q", tokens, err, tc.value)
			}
			if len(pieces) != 1 || pieces[0].Raw != tc.source {
				t.Fatalf("formatting spelling changed: %v", pieces)
			}
		})
	}
}

func TestRejectInvalidUTF8FromStringByteEscapes(t *testing.T) {
	for _, literal := range []string{`"\xff"`, `"\377"`, `"\xc3"`, `"\xc3A"`, `"\xa9"`} {
		t.Run(literal, func(t *testing.T) {
			src := "  " + literal
			_, err := Scan("main.nutria", src)
			var diag *token.Diagnostic
			want := token.Span{1, 3, 1, int32(len(src) + 1)}
			if !errors.As(err, &diag) || diag.Code != token.Unexpected || diag.Range != want || diag.Message != "string escapes must decode to valid UTF-8" {
				t.Fatalf("unexpected diagnostic: %#v, %v; want span %v", diag, err, want)
			}
			if _, _, err := ScanLayout("main.nutria", src); !errors.As(err, &diag) {
				t.Fatalf("formatter lexer accepted invalid UTF-8: %v", err)
			}
		})
	}
}
