package compiler

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/nutria-lang/nutriac/token"
)

func TestListPopAliasesAndIndependentCopies(t *testing.T) {
	entry := source(t, t.TempDir(), "main.nutria", listImports+`fun Main() {
  let original = [1, {"count": 2}, null]
  let alias = original
  let snapshot = list.Slice(original, 0, Len(original))
  let result = list.TryPop(alias)
  match result {
    ok(item) { Println(item, Len(original), Len(snapshot)) }
    err(code, _) { Println(code) }
  }
  let removed = list.Pop(original)
  removed["count"] = 9
  Println(json.Dumps(alias), json.Dumps(snapshot))
  for entry := original { break }
  Println(list.Pop(alias))
  match list.TryPop(original) {
    ok(item) { Println(item) }
    err(code, message) { Println(code, message) }
  }
  Println(Len(original))
}
`)
	const want = "null 2 3\n[1] [1,{\"count\":9},null]\n1\nempty_list cannot pop from an empty list\n0\n"
	var out bytes.Buffer
	if err := Run(entry, &out); err != nil || out.String() != want {
		t.Fatalf("got %q, %v; want %q", out.String(), err, want)
	}
}

func TestListPopDiagnostics(t *testing.T) {
	for _, tc := range []struct{ name, setup, callee, body, closer, want string }{
		{"strict empty", "", "Pop", "([])", "", "cannot pop from an empty list"},
		{"strict arity", "", "Pop", "()", "", "list.Pop expects one list"},
		{"try arity", "", "TryPop", "([], 0)", "", "list.TryPop expects one list"},
		{"try wrong type", "", "TryPop", "({})", "", "list.TryPop expects a list, got dictionary"},
		{"strict iteration", "let xs = [1]; for item := xs {\n", "Pop", "(xs)", "}\n", "cannot pop from a list during iteration"},
		{"try alias iteration", "let xs = [1]; let alias = xs; for item := xs {\n", "TryPop", "(alias)", "}\n", "cannot pop from a list during iteration"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			entry := source(t, t.TempDir(), "main.nutria", listImports+"fun Main() {\n"+tc.setup+"  list."+tc.callee+tc.body+"\n"+tc.closer+"  Println(\"continued\")\n}\n")
			wantLine := 4
			if tc.setup != "" {
				wantLine++
			}
			var out bytes.Buffer
			var diag *token.Diagnostic
			if err := RunWithSource(entry, &out); !errors.As(err, &diag) || !strings.Contains(diag.Message, tc.want) || diag.At.Line != wantLine || !strings.Contains(diag.SourceLine, "list."+tc.callee) || out.Len() != 0 {
				t.Fatalf("got %q, %v; want %q at call site on line %d", out.String(), err, tc.want, wantLine)
			}
		})
	}
}

func TestListTryPopRejectsSortingThroughAlias(t *testing.T) {
	entry := source(t, t.TempDir(), "main.nutria", listImports+`fun Main() {
  let xs = []
  list.Append(xs, {"owner": xs})
  list.Append(xs, {"owner": xs})
  list.Sorted(xs, Compare)
  Println("continued")
}
fun Compare(a, b) {
  list.TryPop(a["owner"])
  ret false
}
`)
	var out bytes.Buffer
	var diag *token.Diagnostic
	if err := RunWithSource(entry, &out); !errors.As(err, &diag) || diag.Message != "cannot pop from the input list during sorting" || !strings.Contains(diag.SourceLine, "list.TryPop") || out.Len() != 0 {
		t.Fatalf("got %q, %v; want fatal sorting diagnostic at TryPop", out.String(), err)
	}
}

func TestListPopReleasesBackingSlot(t *testing.T) {
	last := &list{}
	xs := &list{boxed: []any{int64(1), last}}
	backing := xs.boxed
	m := &machine{}
	got := popList("list.Pop", false)(m, token.Pos{}, []any{xs})
	if got != last || len(xs.boxed) != 1 || backing[1] != nil || m.steps != 1 {
		t.Fatal("pop should return the original value, clear its slot, and charge one step")
	}
}

func TestListTryPopBudgetDoesNotMutate(t *testing.T) {
	xs := &list{boxed: []any{int64(1)}}
	m := &machine{steps: DefaultRunSteps}
	defer func() {
		diag, ok := recover().(*token.Diagnostic)
		if !ok || !strings.Contains(diag.Message, "execution step limit exceeded") || len(xs.boxed) != 1 || xs.boxed[0] != int64(1) {
			t.Fatal("TryPop should stop on execution budget without changing the list")
		}
	}()
	popList("list.TryPop", true)(m, token.Pos{}, []any{xs})
}
