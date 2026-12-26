package compiler

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nutria-lang/nutriac/token"
)

func TestSetFromListValuesAndOrder(t *testing.T) {
	entry := source(t, t.TempDir(), "main.nutria", `pkg main
import (collections/set, collections/list, enc/json)
fun Main() {
    let input = ["b", 1, "a", "b", "1", true, 1, false]
    let seen = set.FromList(input)
    let empty = set.FromList([])
    Println(Len(seen), Len(empty), set.Contains(seen, 1), set.Contains(seen, "1"))
    let members = []
    for member := seen { list.Append(members, member) }
    Println(json.Dumps(members))
    list.Append(input, "only in list")
    set.Add(seen, "only in set")
    Println(Len(input), set.Contains(seen, "only in list"), set.Contains(set.FromList(input), "only in set"))
}
`)
	var out bytes.Buffer
	const want = "6 0 true true\n[\"b\",1,\"a\",\"1\",true,false]\n9 false false\n"
	if err := Run(entry, &out); err != nil || out.String() != want {
		t.Fatalf("got %q, %v; want %q", out.String(), err, want)
	}
}

func TestSetFromListCallSiteDiagnostics(t *testing.T) {
	for _, tc := range []struct{ call, message string }{
		{`set.FromList()`, "expects one list"},
		{`set.FromList([], [])`, "expects one list"},
		{`set.FromList({})`, "expects a list, got dictionary"},
		{`set.FromList(["b", null, 2.1])`, "index 1 must be a string, integer, or boolean; got null"},
		{`set.FromList(["b", 2.1])`, "index 1 must be a string, integer, or boolean; got float"},
		{`set.FromList([[1]])`, "index 0 must be a string, integer, or boolean; got list"},
	} {
		t.Run(tc.call, func(t *testing.T) {
			entry := source(t, t.TempDir(), "main.nutria", setImports+"fun Main() {\n    "+tc.call+"\n    Println(\"continued\")\n}\n")
			var out bytes.Buffer
			var diag *token.Diagnostic
			if err := RunWithSource(entry, &out); !errors.As(err, &diag) ||
				diag.At.Line != 4 || !strings.Contains(diag.SourceLine, tc.call) ||
				!strings.Contains(diag.Message, tc.message) || out.Len() != 0 {
				t.Fatalf("got %q, %v; want %q at the call site", out.String(), err, tc.message)
			}
		})
	}
}

func TestSetFromListChargesAllItemsBeforeScanning(t *testing.T) {
	pos := token.Pos{Line: 7, Column: 9}
	m := &machine{steps: DefaultRunSteps - 3}
	xs := &list{boxed: []any{"same", "same", "same"}}
	s := setFromList(m, pos, []any{xs}).(*ordered)
	if m.steps != DefaultRunSteps || len(s.keys) != 1 {
		t.Fatalf("charged %d steps; want 3 for the three items", m.steps-(DefaultRunSteps-3))
	}
	m.steps = DefaultRunSteps - 1
	defer func() {
		diag, ok := recover().(*token.Diagnostic)
		if !ok || diag.At != pos || !strings.Contains(diag.Message, "execution step limit exceeded") ||
			m.steps != DefaultRunSteps-1 {
			t.Fatal("budget must fail at the call before reading the invalid first item")
		}
	}()
	setFromList(m, pos, []any{&list{boxed: []any{nil, "second"}}})
}

func BenchmarkSetFromList(b *testing.B) {
	const total = 25000
	for _, unique := range []int{1000, total} {
		b.Run(fmt.Sprintf("%dUnique", unique), func(b *testing.B) {
			want := make([]any, unique)
			for i := range want {
				want[i] = fmt.Sprintf("src/group-%03d/file-%05d.nutria", i%100, i)
			}
			input := &list{boxed: make([]any, total)}
			for i := range input.boxed {
				input.boxed[i] = want[i%unique]
			}
			// Both paths receive the same prebuilt list and return a new set.
			for _, variant := range []struct{ name, body string }{
				{"FromList", "ret set.FromList(input)"},
				{"AddLoop", "let seen = set.New(); for item := input { set.Add(seen, item) }; ret seen"},
			} {
				b.Run(variant.name, func(b *testing.B) {
					root := b.TempDir()
					entry := filepath.Join(root, "main.nutria")
					program := setImports + "fun Main() {}\nfun Convert(input) { " + variant.body + " }\n"
					if err := os.WriteFile(entry, []byte(program), 0600); err != nil {
						b.Fatal(err)
					}
					var m machine
					fn := m.prepare(entry, io.Discard, false).pkg.funcs["Convert"]
					args := []any{input}
					run := func() *ordered {
						m.steps = 0
						return m.call(fn, fn.decl.Name.At, args).(*ordered)
					}
					verify := func(s *ordered) {
						b.Helper()
						if len(s.keys) != unique || len(s.items) != unique {
							b.Fatalf("got %d ordered entries and %d members; want %d", len(s.keys), len(s.items), unique)
						}
						for i, key := range s.keys {
							if key != want[i] {
								b.Fatalf("key %d: got %v, want %s", i, key, want[i])
							}
						}
					}
					verify(run())
					b.ReportAllocs()
					b.ResetTimer()
					var got *ordered
					for i := 0; i < b.N; i++ {
						got = run()
					}
					b.StopTimer()
					verify(got)
					b.ReportMetric(float64(m.steps), "steps/op")
				})
			}
		})
	}
}
