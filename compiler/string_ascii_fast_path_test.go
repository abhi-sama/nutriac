package compiler

import (
	"io"
	"reflect"
	"testing"
)

func TestStringIterationOneBindingRawInput(t *testing.T) {
	entry := source(t, t.TempDir(), "main.nutria", `pkg main
import collections/list
fun Collect(s: String) List {
    let result = []
    for ch := s {
        list.Append(result, ch)
    }
    ret result
}
fun Control(s: String) String {
    for ch := s {
        if ch == "A" { continue }
        if ch == "B" { break }
        ret ch
    }
    ret "none"
}
fun Main() {}
`)
	m := machine{}
	pkg, at := m.preparePackage(entry, io.Discard, false)
	ascii := make([]byte, 128)
	for i := range ascii {
		ascii[i] = byte(i)
	}
	for _, input := range []string{"", string(ascii), "éA🙂é", "x\xff\xc0\x80\xe2\x82", "a�b"} {
		var expected []any
		for _, r := range input {
			expected = append(expected, string(r))
		}
		m.steps = 0
		got := m.call(pkg.funcs["Collect"], at, []any{input}).(*list)
		if len(got.items) != len(expected) || (len(expected) > 0 && !reflect.DeepEqual(got.items, expected)) {
			t.Fatalf("input %q: got %q, want %q", input, got.items, expected)
		}
		t.Logf("collect len=%d steps=%d", len(expected), m.steps)
	}
	for _, test := range []struct{ in, want string }{{"Aé🙂", "é"}, {"AA B", " "}, {"ABA", "none"}, {"", "none"}, {"AA\xffB", "�"}} {
		m.steps = 0
		if got := m.call(pkg.funcs["Control"], at, []any{test.in}); got != test.want {
			t.Fatalf("input %q: got %q, want %q", test.in, got, test.want)
		}
		t.Logf("control %q steps=%d", test.in, m.steps)
	}
}
