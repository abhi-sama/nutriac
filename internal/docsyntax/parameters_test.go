package docsyntax

import (
	"reflect"
	"testing"
)

func TestSplitParameters(t *testing.T) {
	for _, tc := range []struct {
		in   string
		want []string
	}{
		{"", nil},
		{"x: Int, y: Float", []string{"x: Int", "y: Float"}},
		{`sep: String = ", "`, []string{`sep: String = ", "`}},
		{`lines, mode = "a\", b"`, []string{"lines", `mode = "a\", b"`}},
		{`x = "a\\", y`, []string{`x = "a\\"`, "y"}},
		{`x = ")"`, []string{`x = ")"`}},
	} {
		got, err := SplitParameters(tc.in)
		if err != nil || !reflect.DeepEqual(got, tc.want) {
			t.Fatalf("%q: %q, %v", tc.in, got, err)
		}
	}
	for _, s := range []string{"x,y", `x = "unterminated`, `x = "escaped closing quote\"`} {
		if _, err := SplitParameters(s); err == nil {
			t.Fatalf("accepted malformed %q", s)
		}
	}
}
