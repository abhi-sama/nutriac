package compiler

import (
	"fmt"
	"io"
	"reflect"
	"testing"

	"github.com/nutria-lang/nutriac/token"
)

func TestKnownSetAndAppendCallBoundaryParity(t *testing.T) {
	entry := source(t, t.TempDir(), "main.nutria", `pkg main
import (collections/set as bag, collections/list as seq)
fun Main() {}
fun Insert(s, p) { ret bag.Add(s, p) }
fun Append(s, p) { ret seq.Append(s, p) }
`)
	for _, name := range []string{"Insert", "Append"} {
		t.Run(name, func(t *testing.T) {
			type observed struct {
				result               any
				diag                 *token.Diagnostic
				steps, nesting, size int
			}
			run := func(optimized bool, budget, nesting int) (o observed) {
				var m machine
				main := m.prepare(entry, io.Discard, false)
				fn := main.pkg.funcs[name]
				expr := fn.decl.Body[0].Value
				if m.knownCalls[expr] == nil {
					t.Fatal("call not recognized as a builtin")
				}
				if !optimized {
					m.knownCalls = nil
				}
				m.stepBudgetDelta = budget - DefaultRunSteps
				m.nesting = nesting
				var receiver any = newOrdered(true)
				if name == "Append" {
					receiver = &list{}
				}
				f := frame{fn: fn, params: [4]any{receiver, "path"}}
				var err error
				defer func() {
					o.steps, o.nesting = m.steps, m.nesting
					switch r := receiver.(type) {
					case *ordered:
						o.size = len(r.keys)
					case *list:
						o.size = len(r.boxed)
					}
					if err != nil {
						o.diag = err.(*token.Diagnostic)
					}
				}()
				defer m.captureDiagnostic(&err)
				o.result = m.eval(&f, expr)
				return
			}
			for _, depth := range []int{0, 31, 510, 511, 512} {
				for limit := 1; limit <= 9; limit++ {
					want, got := run(false, limit, depth), run(true, limit, depth)
					if !reflect.DeepEqual(got, want) {
						fmtDiag := func(o observed) string { return fmt.Sprintf("%+v %v", o, o.diag) }
						t.Fatalf("depth %d limit %d: got %s, want %s", depth, limit, fmtDiag(got), fmtDiag(want))
					}
				}
			}
		})
	}
}
