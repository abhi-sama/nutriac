package compiler

import (
	"io"
	"testing"
)

func TestListIterationOptionalIndex(t *testing.T) {
	entry := source(t, t.TempDir(), "main.nutria", `pkg main
import collections/list
fun Main() {}
fun Last(xs: List) Int {
    let last = -1
    for val := xs {
        last = val
    }
    ret last
}
fun LastIndex(xs: List) Int {
    let last = -1
    for i, val := xs {
        if i != val { ret -2 }
        last = i
    }
    ret last
}
fun Early(xs: List) Int {
    let last = -1
    for val := xs {
        if val == 0 { continue }
        last = val
        break
    }
    list.Append(xs, 37)
    ret last
}
`)
	m := machine{}
	pkg, at := m.preparePackage(entry, io.Discard, false)
	for _, n := range []int{0, 1, 255, 256, 257, 10000} {
		xs := &list{items: make([]any, n)}
		for i := range xs.items {
			xs.items[i] = int64(i)
		}
		for _, fn := range []string{"Last", "LastIndex"} {
			m.steps = 0
			got := m.call(pkg.funcs[fn], at, []any{xs})
			if got != int64(n-1) {
				t.Fatalf("%s(%d) = %v", fn, n, got)
			}
			t.Logf("%s n=%d steps=%d", fn, n, m.steps)
		}
	}
	xs := &list{items: []any{int64(0), int64(1), int64(2)}}
	if got := m.call(pkg.funcs["Early"], at, []any{xs}); got != int64(1) || len(xs.items) != 4 || xs.iterating != 0 {
		t.Fatalf("loop control or iteration release failed: %v, %v", got, xs)
	}
}
