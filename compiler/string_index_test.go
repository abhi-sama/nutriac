package compiler

import (
	"math"
	"strings"
	"testing"
)

func TestStringIndexCursorParity(t *testing.T) {
	var c stringIndexCursor
	mixed := "aé中🙂e\u0301\xff\xc0z"
	prefix := mixed[:3]
	base := strings.Repeat("x", 40)
	left := base + "é🙂A"
	right := base + "ø中B"
	clone := strings.Clone(left)
	for _, tc := range []struct {
		s string
		i int64
	}{
		{"", 0}, {mixed, 0}, {mixed, 1}, {mixed, 2}, {mixed, 3},
		{mixed, 3}, {mixed, 1}, {mixed, 6}, {mixed, 7}, {mixed, 8},
		{mixed, 9}, {mixed, math.MaxInt64}, {mixed, 2},
		{prefix, 2}, {prefix, 1}, {mixed, 3},
		{left, 41}, {right, 41}, {left, 42}, {right, 42}, {clone, 41},
		{clone, 0}, {"", 0}, {mixed, 7},
	} {
		runes := []rune(tc.s)
		ok := tc.i >= 0 && tc.i < int64(len(runes))
		got, valid := c.at(tc.s, tc.i)
		if valid != ok || ok && got != runes[tc.i] {
			t.Fatalf("at(%q,%d) = %q,%v; valid=%v", tc.s, tc.i, got, valid, ok)
		}
	}
}
