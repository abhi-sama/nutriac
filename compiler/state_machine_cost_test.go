//go:build !js && !wasip1

package compiler

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/nutria-lang/nutriac/ast"
	"github.com/nutria-lang/nutriac/token"
)

const smvDir = "../experiments/state-machine-verification"

var smvSink any
var smvAST *ast.Program

func smvRead(t testing.TB, name string) string {
	t.Helper()
	p, err := os.ReadFile(filepath.Join(smvDir, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(p)
}
func smvParse(t testing.TB, source string) *ast.Program {
	t.Helper()
	f, err := Parse("embedded.nutria", source)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

// Test-only approximation of embeddedProgram's private fresh setup. No new public API.
func smvLink(f *ast.Program, vm bool) (*machine, *module) {
	ctx := context.Background()
	m := &machine{out: io.Discard, embedded: &embeddedRun{ctx: ctx, done: ctx.Done()}}
	if vm {
		m.enableBytecode(true)
	}
	p := &module{name: f.Package.Text, funcs: make(map[string]*function)}
	m.linkPackage(p, []*ast.Program{f}, "")
	m.mainEntry(p, token.Pos{File: "embedded.nutria", Line: 1, Column: 1})
	return m, p
}

// Mirrors the read-only linked metadata transfer used by parallel workers.
// This is intentionally a private test-only pure-model experiment, not an
// API or a claim that arbitrary programs, adapters, or returned mutable objects are safe.
func smvFreshLinked(parent *machine, vm bool) *machine {
	ctx := context.Background()
	m := &machine{out: io.Discard, embedded: &embeddedRun{ctx: ctx, done: ctx.Done()}, closures: parent.closures, knownCalls: parent.knownCalls, recordLiterals: parent.recordLiterals, enumValues: parent.enumValues, hasEnums: parent.hasEnums}
	if vm {
		m.enableBytecode(true)
	}
	return m
}
func TestPreparedPureStateMachineIsolation(t *testing.T) {
	source := smvRead(t, "cost-model.nutria.txt") + "\n" + smvRead(t, "cost-fixtures.nutria.txt") + "\nfun Main() {}"
	parent, p := smvLink(smvParse(t, source), false)
	at := token.Pos{File: "embedded.nutria", Line: 1, Column: 1}
	rows := parent.call(p.funcs["CostCases"], at, nil).(*list)
	oldSteps := parent.steps
	// Each independently allocated machine owns its budget, scratch, output,
	// cancellation and lazy VM/typed caches; read-only linked model metadata is shared.
	for i := 0; i < 4; i++ {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			t.Parallel()
			for j := 0; j < rows.length(); j++ {
				m := smvFreshLinked(parent, false)
				if m.call(p.funcs["CostCheck"], at, []any{rows.item(j)}) != true || m.steps == 0 || parent.steps != oldSteps {
					t.Fatal("isolated prepared fixture mismatch")
				}
			}
		})
	}
}

func smvVM(m *machine, fn *function) (hits int, eligible bool) {
	if m.bytecode == nil {
		return 0, false
	}
	v := reflect.ValueOf(m.bytecode).Elem()
	executed := v.FieldByName("executed")
	if !executed.IsValid() {
		return 0, false
	}
	plan := v.FieldByName("plans").MapIndex(reflect.ValueOf(fn))
	return int(executed.Int()), plan.IsValid() && !plan.IsNil()
}
func TestStateMachineExecutorEvidence(t *testing.T) {
	if !ExperimentalVMAvailable {
		t.Skip("explicit VM not linked")
	}
	source := smvRead(t, "cost-model.nutria.txt") + "\n" + smvRead(t, "cost-fixtures.nutria.txt") + "\nfun Main() {}"
	m, p := smvLink(smvParse(t, source), true)
	m.embedded = nil // Native, not the public embedding API.
	m.stepBudgetDelta = MaxRunSteps - DefaultRunSteps
	at := token.Pos{File: "embedded.nutria", Line: 1, Column: 1}
	if got := m.call(p.funcs["CostBatch"], at, []any{int64(10000)}); got != int64(10000) {
		t.Fatal(got)
	}
	hits, eligible := smvVM(m, p.funcs["Step"])
	t.Logf("native explicit VM: step plan eligible=%t bytecode calls=%d typed range hits=%d typed list hits=%d billed steps=%d", eligible, hits, m.typedLoopHits, m.typedLoopListHits, m.steps)
}

func BenchmarkStateMachineCosts(b *testing.B) {
	model := smvRead(b, "cost-model.nutria.txt")
	source := model + "\n" + smvRead(b, "cost-fixtures.nutria.txt") + "\nfun Main() { Println(CostBatch(10000)) }"
	single := smvRead(b, "cost-single.nutria.txt")
	at := token.Pos{File: "embedded.nutria", Line: 1, Column: 1}
	for _, mode := range []string{"reference", "experimentalVM"} {
		vm := mode == "experimentalVM"
		if vm && !ExperimentalVMAvailable {
			continue
		}
		b.Run(mode, func(b *testing.B) {
			b.Run("ParseSingle", func(b *testing.B) {
				b.ReportAllocs()
				for i := 0; i < b.N; i++ {
					smvAST = smvParse(b, single)
				}
			})
			b.Run("LinkSingleParsed", func(b *testing.B) {
				b.ReportAllocs()
				for i := 0; i < b.N; i++ {
					b.StopTimer()
					freshAST := smvParse(b, single)
					b.StartTimer()
					m, _ := smvLink(freshAST, vm)
					smvSink = m
				}
			})
			b.Run("FreshScalarInternal", func(b *testing.B) {
				b.ReportAllocs()
				steps := 0
				for i := 0; i < b.N; i++ {
					m, p := smvLink(smvParse(b, single), vm)
					m.call(p.funcs["Main"], at, nil)
					steps = m.steps
				}
				b.ReportMetric(float64(steps), "steps/op")
			})
			b.Run("FreshBatch10000", func(b *testing.B) {
				b.ReportAllocs()
				steps := 0
				for i := 0; i < b.N; i++ {
					m, p := smvLink(smvParse(b, source), vm)
					m.stepBudgetDelta = MaxRunSteps - DefaultRunSteps
					got := m.call(p.funcs["CostBatch"], at, []any{int64(10000)})
					if got != int64(10000) {
						b.Fatal(got)
					}
					steps = m.steps
				}
				b.ReportMetric(float64(steps), "steps/op")
				b.ReportMetric(10000, "transitions/op")
			})
			for _, n := range []int{1, 64} {
				input := smvRead(b, fmt.Sprintf("cost-input-%d.json", n))
				wsource := model + "\n" + smvRead(b, "wire.nutria")
				b.Run(fmt.Sprintf("FreshWireInternal%d", n), func(b *testing.B) {
					b.ReportAllocs()
					steps := 0
					for i := 0; i < b.N; i++ {
						m, p := smvLink(smvParse(b, wsource), vm)
						m.scriptArgs = []string{input}
						m.call(p.funcs["Main"], at, nil)
						steps = m.steps
					}
					b.ReportMetric(float64(steps), "steps/op")
					b.ReportMetric(float64(n), "transitions/op")
				})
			}

			f := smvParse(b, source)
			m, p := smvLink(f, vm)
			m.stepBudgetDelta = MaxRunSteps - DefaultRunSteps
			rows := m.call(p.funcs["CostCases"], at, nil).(*list)
			if rows.length() != 19 {
				b.Fatalf("fixture count: got %d, want 19", rows.length())
			}
			for i := 0; i < rows.length(); i++ {
				r := rows.item(i)
				if m.call(p.funcs["CostCheck"], at, []any{r}) != true {
					b.Fatal("fixture mismatch", i)
				}
			}
			step := p.funcs["Step"]
			r := rows.item(6).(*tupleValue)
			args := r.items[:2]
			want := m.call(step, at, args).(inputResult)
			if want.failure != nil {
				b.Fatal("expected success")
			}
			b.Run("WarmStep", func(b *testing.B) {
				b.ReportAllocs()
				m.steps = 0
				_ = m.call(step, at, args)
				steps := m.steps
				before, eligible := smvVM(m, step)
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					m.steps, m.written = 0, 0
					smvSink = m.call(step, at, args)
				}
				b.StopTimer()
				after, _ := smvVM(m, step)
				if result := smvSink.(inputResult); result.failure != nil {
					b.Fatal("unexpected failure")
				}
				b.ReportMetric(float64(steps), "steps/op")
				b.ReportMetric(float64(after-before)/float64(b.N), "vm_calls/op")
				if eligible {
					b.ReportMetric(1, "step_vm_eligible")
				} else {
					b.ReportMetric(0, "step_vm_eligible")
				}
			})
			b.Run("FreshLinkedStep", func(b *testing.B) {
				b.ReportAllocs()
				steps := 0
				for i := 0; i < b.N; i++ {
					isolated := smvFreshLinked(m, vm)
					smvSink = isolated.call(step, at, args)
					steps = isolated.steps
				}
				b.ReportMetric(float64(steps), "steps/op")
			})

			b.Run("WarmBatch10000", func(b *testing.B) {
				b.ReportAllocs()
				before, _ := smvVM(m, step)
				steps := 0
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					m.steps, m.written = 0, 0
					got := m.call(p.funcs["CostBatch"], at, []any{int64(10000)})
					if got != int64(10000) {
						b.Fatal(got)
					}
					steps = m.steps
				}
				b.StopTimer()
				after, _ := smvVM(m, step)
				b.ReportMetric(float64(steps), "steps/op")
				b.ReportMetric(float64(after-before)/float64(b.N), "vm_calls/op")
				b.ReportMetric(10000, "transitions/op")
			})
			// Isolate exact native JSON parser and serializer from record construction,
			// Step, invariants, Go host codec, and parse/link overhead.
			for _, n := range []int{1, 64} {
				input := []byte(smvRead(b, fmt.Sprintf("cost-input-%d.json", n)))
				var raw []json.RawMessage
				if err := json.Unmarshal([]byte(smvRead(b, fmt.Sprintf("cost-output-%d.json", n))), &raw); err != nil || len(raw) != n {
					b.Fatal(err)
				}
				vals := make([]any, n)
				expectedJSON := make([]string, n)
				for i, p := range raw {
					m.steps = 0
					vals[i] = m.decodeJSON(at, p)
					expectedJSON[i] = m.encodeJSON(at, vals[i])
					var a, z any
					if json.Unmarshal(p, &a) != nil || json.Unmarshal([]byte(expectedJSON[i]), &z) != nil || !reflect.DeepEqual(a, z) {
						b.Fatalf("JSON roundtrip mismatch: %s", p)
					}
				}
				b.Run(fmt.Sprintf("NutriaJSONLoads%d", n), func(b *testing.B) {
					b.ReportAllocs()
					steps := 0
					for i := 0; i < b.N; i++ {
						m.steps = 0
						smvSink = m.decodeJSON(at, input)
						steps = m.steps
					}
					b.ReportMetric(float64(steps), "steps/op")
				})
				b.Run(fmt.Sprintf("NutriaJSONDumps%d", n), func(b *testing.B) {
					results := make([]string, len(vals))
					b.ReportAllocs()
					b.ResetTimer()
					steps := 0
					for i := 0; i < b.N; i++ {
						m.steps = 0
						for j, v := range vals {
							results[j] = m.encodeJSON(at, v)
						}
						steps = m.steps
					}
					b.StopTimer()
					for j, got := range results {
						if got != expectedJSON[j] {
							b.Fatalf("output %d mismatch", j)
						}
					}
					smvSink = results
					b.ReportMetric(float64(steps), "steps/op")
				})
			}
		})
	}
}
