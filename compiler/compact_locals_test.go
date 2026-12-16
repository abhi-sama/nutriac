package compiler

import (
	"bytes"
	"io"
	"testing"
)

func TestLocalSlotsLexicalScopesAndFallback(t *testing.T) {
	entry := recordProject(t, map[string]string{"main.nutria": `pkg main
fun Shadow() { ret 7 }
fun Reuse() {
    let a = 0
    for i := 1..4 {
        let (left, right) = (i, 10)
        if left == 2 { continue }
        a += left + right
    }
    if true {
        let Shadow = Shadow()
        a += Shadow
    }
    if true {
        let Shadow = null
        if Shadow == null { a += 2 }
    }
    ret a + Shadow()
}
fun Spread() {
    let total = 0
    for i, pair := [(3, 9), (1, 2)] {
        let (low, high) = pair
        if i == 1 { break }
        total += high - low
    }
    ret total
}
fun Captures() {
    let y = 2
    let f = fun(x) { ret x + y }
    y = 99
    ret f(1)
}
fun Wide() {
    let a = 1; let b = 2; let c = 3
    let d = 4; let e = 5; let f = 6
    let g = 7; let h = 8; let i = 9
    ret a + b + c + d + e + f + g + h + i
}
fun Main() { Println(Reuse(), Spread(), Captures(), Wide()) }
`})
	m := machine{}
	pkg, _ := m.preparePackage(entry, io.Discard, false)
	for _, name := range []string{"Reuse", "Spread"} {
		if !pkg.funcs[name].compactLocals {
			t.Fatalf("%s should use indexed locals", name)
		}
	}
	for _, name := range []string{"Captures", "Wide"} {
		if pkg.funcs[name].compactLocals {
			t.Fatalf("%s should use ordinary resolution", name)
		}
	}
	var out bytes.Buffer
	if err := Run(entry, &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "54 6 3 45\n" {
		t.Fatalf("got %q", out.String())
	}
}

// Check peak live bindings rather than the total number of declarations,
// and verify recursive calls and panic exits release their own scratch.
func TestCompactFrameReuseAndUnwind(t *testing.T) {
	entry := recordProject(t, map[string]string{"main.nutria": `pkg main
fun Main() {}
fun Recur(n) {
    let x = n
    if n > 0 { ret Recur(n - 1) + x }
    ret x
}
fun Disjoint() {
    let total = 0
    if true { let a = 1; let b = 2; let c = 3; let d = 4; total += a+b+c+d }
    if true { let a = 5; let b = 6; let c = 7; let d = 8; total += a+b+c+d }
    let (_, _, _, _, _, _, _, _, last) = (0, 1, 2, 3, 4, 5, 6, 7, 8)
    ret total + last
}
fun Bad() {
    let a = [1, 2]
    ret a[3]
}
`})
	m := machine{}
	pkg, at := m.preparePackage(entry, io.Discard, false)
	for _, name := range []string{"Recur", "Disjoint", "Bad"} {
		if !pkg.funcs[name].compactLocals {
			t.Fatalf("%s should use compact locals", name)
		}
	}
	m.call(pkg.funcs["Main"], at, nil)
	if m.compactFree != nil {
		t.Fatal("ordinary call allocated compact scratch")
	}
	if got := m.call(pkg.funcs["Recur"], at, []any{int64(3)}); got != int64(6) {
		t.Fatalf("recursive result: %v", got)
	}
	free := m.compactFree
	if got := m.call(pkg.funcs["Disjoint"], at, nil); got != int64(44) {
		t.Fatalf("disjoint-scope result: %v", got)
	}
	if m.compactFree != free {
		t.Fatal("non-recursive invocation did not reuse scratch")
	}
	var err error
	func() {
		defer m.captureDiagnostic(&err)
		m.call(pkg.funcs["Bad"], at, nil)
	}()
	if err == nil {
		t.Fatal("expected bad-index diagnostic")
	}
	count := 0
	for scratch := m.compactFree; scratch != nil; scratch = scratch.next {
		count++
		if count > 4 || scratch.used != 0 || scratch.bindings != ([compactWidth]localBinding{}) {
			t.Fatal("scratch cycle, live count, or retained binding after unwind")
		}
	}
	if count != 4 {
		t.Fatalf("expected one scratch table per active depth, got %d", count)
	}
}

func TestNoLocalsNestedReturn(t *testing.T) {
	entry := recordProject(t, map[string]string{"main.nutria": `pkg main
fun Main() {}
fun Before(a, b) {
    if a != b { ret a < b }
    ret false
}
fun Nested(a) {
    if a { let x = 1; ret x }
    ret 0
}
`})
	m := machine{}
	pkg, at := m.preparePackage(entry, io.Discard, false)
	before := pkg.funcs["Before"]
	if !before.noLocals || pkg.funcs["Nested"].noLocals {
		t.Fatal("scope elision must account for nested declarations")
	}
	if got := m.call(before, at, []any{int64(1), int64(2)}); got != true {
		t.Fatalf("nested return got %v", got)
	}
	if got := m.call(before, at, []any{int64(2), int64(2)}); got != false {
		t.Fatalf("fallthrough got %v", got)
	}
}
