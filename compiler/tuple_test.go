package compiler

import (
	"bytes"
	"errors"
	"io"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nutria-lang/nutriac/token"
)

func TestTupleValues(t *testing.T) {
	entry := recordProject(t, map[string]string{
		"main.nutria": `pkg main
import pairs
import collections/list
rec PairBox { value: Tuple }
rec P { id }
rec Other { id }
fun Main() {
    let log = []
    let bounds = pairs.Bounds(log)
    let stored = [bounds]
    let (_, high) = stored[0]
    let (low, nested) = bounds
    let (label, _) = nested
    let box = PairBox { value: bounds }
    Println(log, low, high == ("high", true), label, box.value == bounds)
    Println((1, 2) == (1, 2), (1, 2) != (2, 1), (1, 2) == (1, 2, 3))
    Println((1, 2) == (1.0, 2), (1, 2) == [1, 2], [1, 2] == (1, 2))
    Println((P { id: 1 }, 2) == (P { id: 1 }, 2), (P { id: 1 }, 2) == (Other { id: 1 }, 2))
    Println((3), (3, 9,), (3, 9) == ((3), 9))
    let discardItems = []
    let (_, _) = pairs.Bounds(discardItems)
    Println(discardItems)
    let items = [1]
    let prior = (items, 0)
    let (xs, _) = prior
    list.Append(xs, 2)
    Println(prior)
    match bounds {
        case Tuple(t) { let (_, inner) = t; Println(inner) }
        else { Println("wrong type") }
    }
}
`,
		"pairs/main.nutria": `pkg pairs
import collections/list
fun put(log, item) { list.Append(log, item); ret item }
fun Bounds(log) {
    ret (put(log, 3), (put(log, "high"), put(log, true)))
}
`,
	})
	if check := Check(entry, nil); len(check.Diagnostics) != 0 {
		t.Fatalf("check: %v", check.Diagnostics)
	}
	var out bytes.Buffer
	if err := Run(entry, &out); err != nil {
		t.Fatal(err)
	}
	want := "[3, high, true] 3 true high true\ntrue true false\nfalse false false\ntrue false\n3 (3, 9) true\n[3, high, true]\n([1, 2], 0)\n(high, true)\n"
	if out.String() != want {
		t.Fatalf("got %q, want %q", &out, want)
	}
}

func TestTupleDiagnostics(t *testing.T) {
	for _, tc := range []struct {
		name, decls, body, want string
	}{
		{"empty", "", "let p = ()", "empty tuple"},
		{"one", "", "let p = (1,)", "requires at least two values"},
		{"also not multiple return", "fun Both() { ret 1, 2 }", "", "expected a newline or semicolon"},
		{"nested pattern", "", "let (x, (y, z)) = (1, (2, 3))", "expected identifier"},
		{"single pattern", "", "let (x,) = (1, 2)", "at least two slots"},
		{"arity", "", "let (x, _) = (1, 2, 3)", "tuple unpacking expects 2 slots, got 3"},
		{"type", "", "let (x, _) = [1, 2]", "tuple unpacking expects a Tuple, got list"},
		{"duplicate", "", "let (x, x) = (1, 2)", "would shadow a visible local"},
		{"scope", "", "if true { let (x, y) = (1, 2) }; Println(x)", "undefined name x"},
		{"let initializer scope", "", "let (x, y) = (1, x)", "undefined name x"},
		{"import collision", "", "let (list, list_) = (1, 2)", "would shadow an import alias"},
		{"discard unreadable", "", "let (_, y) = (1, 2); Println(_)", "discard cannot be read"},
		{"no indexing", "", "let p = (1, 2); Println(p[0])", "index"},
		{"no indexed assignment", "", "let p = (1, 2); p[0] = 3", "dictionary"},
		{"no ordering", "", "Println((1, 2) < (1, 3))", "requires comparable operands"},
		{"no key", "", "Println({(1, 2): 3})", "dictionary keys and set elements"},
		{"no closure", "", "let p = (1, fun() { ret 2 })", "cannot store a closure"},
		{"contract", "fun Use(p: Tuple) { ret p }", "Use([1, 2])", "parameter p expects Tuple, got List"},
		{"contract only outer", "fun Use(p: Tuple) { let (a, b) = p; ret a + b }", "Use((1, 2, 3))", "tuple unpacking expects 2 slots, got 3"},
		{"incomparable after mismatch", "", "Println((1, []) == (2, []))", "tuple[1] does not support =="},
		{"incomparable through record", "rec Wrap { pair }", "Println(Wrap { pair: (1, (2, [])) } != Wrap { pair: (1, (2, 3)) })", "Wrap.pair[1][1] does not support =="},
		{"incomparable through tuple", "rec Wrap { items }", "Println((1, Wrap { items: [] }) == (1, Wrap { items: [] }))", "tuple[1].items does not support =="},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := "pkg main\nimport collections/list\n" + tc.decls + "\nfun Main() { " + tc.body + " }\n"
			entry := recordProject(t, map[string]string{"main.nutria": src})
			if err := Run(entry, io.Discard); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v, want %q", err, tc.want)
			}
		})
	}
}

func TestTupleCheckAndDefinition(t *testing.T) {
	src := "pkg main\nfun Main() {\n    let (low, high) = (3, 9)\n    Println(high - low)\n}\n"
	entry := recordProject(t, map[string]string{"main.nutria": src})
	if c := Check(entry, nil); len(c.Diagnostics) != 0 {
		t.Fatalf("check: %v", c.Diagnostics)
	}
	canonical, err := filepath.EvalSymlinks(entry)
	if err != nil {
		t.Fatal(err)
	}
	d := FindDefinition(entry, nil, canonical, occurrence(t, src, "Println", "high"))
	if d == nil || d.Range != (token.Span{3, 15, 3, 19}) {
		t.Fatalf("definition should be the high binding, got %+v", d)
	}
}

func TestTupleREPL(t *testing.T) {
	var out bytes.Buffer
	repl, err := NewREPL(t.TempDir(), &out)
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{`let p = ("name", 42)`, `let (label, _, _) = p`, `let (label, n) = p`, `(label, n)`} {
		err := repl.Eval(line)
		if strings.Contains(line, "_, _") {
			var d *token.Diagnostic
			if !errors.As(err, &d) || !strings.Contains(d.Message, "expects 3 slots") {
				t.Fatalf("arity error: %v", err)
			}
		} else if err != nil {
			t.Fatalf("%q: %v", line, err)
		}
	}
	if out.String() != "(\"name\", 42)\n" {
		t.Fatalf("got %q", &out)
	}
	tuple := newTupleValue(2)
	tuple.items[0] = &list{items: make([]any, 0, replStateLimit/16)}
	if replStateFits(map[string]any{"tuple": tuple}, nil) {
		t.Fatal("a tuple hid a retained collection from the session limit")
	}
}
