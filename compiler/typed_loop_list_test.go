//go:build nutria_experimental_typed_loop && !nutria_experimental_parallel

package compiler

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

const listWorkProgram = `pkg main
fun Work(xs, seed) {
    let total = seed
    for value := xs {
        total += value
    }
    ret total
}`

func TestTypedNumericListParity(t *testing.T) {
	for _, c := range []struct {
		name   string
		seed   any
		values []any
	}{
		{"Int", int64(0), []any{int64(1), int64(-3), int64(4), int64(7)}},
		{"Float", float64(0.5), []any{float64(1.25), float64(-3.125), math.Copysign(0, -1), float64(7.5)}},
	} {
		t.Run(c.name, func(t *testing.T) {
			m, run := typedLoopRunner(t, listWorkProgram)
			xs := &list{items: append([]any(nil), c.values...)}
			want := run(xs, c.seed)
			steps := m.steps
			m.typedLoopMode = true
			if got := run(xs, c.seed); !loopSame(got, want) || m.steps != steps || m.typedLoopListHits != 1 {
				t.Fatalf("result=%v want=%v steps=%d/%d hits=%d", got, want, m.steps, steps, m.typedLoopListHits)
			}
			// Every short execution budget boundary must agree, including
			// exact diagnostic positions when speculative execution fails.
			for limit := 0; limit <= steps+1; limit++ {
				m.stepBudgetDelta = limit - DefaultRunSteps
				m.typedLoopMode = false
				v, e := loopCapture(run, xs, c.seed)
				n := m.steps
				m.typedLoopMode = true
				v2, e2 := loopCapture(run, xs, c.seed)
				if !loopSame(v, v2) || !reflect.DeepEqual(e, e2) || m.steps != n {
					t.Fatalf("limit %d changed behavior", limit)
				}
				if xs.iterating != 0 || !reflect.DeepEqual(xs.items, c.values) {
					t.Fatal("specialization changed the source list")
				}
			}
		})
	}
}

func TestTypedNumericListMixedReplay(t *testing.T) {
	for _, body := range []string{"total += value", "total += 1"} {
		t.Run(body, func(t *testing.T) {
			m, run := typedLoopRunner(t, "pkg main\nfun Work(xs) { let total = 0; for value := xs { "+body+" }; ret total }\n")
			xs := &list{items: []any{int64(1), int64(2), int64(3), int64(4)}}
			// Populate the numeric plan first, then replace an element via the
			// same list alias. The plan must not assume homogeneity forever.
			m.typedLoopMode = true
			run(xs)
			for _, index := range []int{0, 2, 3} {
				old := xs.items[index]
				xs.items[index] = "not numeric"
				input := append([]any(nil), xs.items...)
				m.typedLoopMode = false
				want, fail := loopCapture(run, xs)
				steps := m.steps
				m.typedLoopMode = true
				hits := m.typedLoopListHits
				got, err := loopCapture(run, xs)
				if !loopSame(got, want) || !reflect.DeepEqual(err, fail) || m.steps != steps || m.typedLoopListHits != hits {
					t.Fatalf("mixed element %d: changed result, diagnostic or steps", index)
				}
				if xs.iterating != 0 || !reflect.DeepEqual(xs.items, input) {
					t.Fatal("source modified or iteration leaked")
				}
				xs.items[index] = old
				run(xs)
				if m.typedLoopListHits != hits+1 {
					t.Fatal("numeric input did not recover after mixed list")
				}
			}
		})
	}
}

func TestTypedNumericListReusesPerIteratorKind(t *testing.T) {
	m, run := typedLoopRunner(t, listWorkProgram)
	inputs := []struct{ xs, seed any }{
		{interval{start: 1, end: 4, step: 1}, int64(0)},
		{&list{items: []any{float64(1), float64(2), float64(3)}}, float64(0)},
		{&list{items: []any{int64(1), int64(2), int64(3)}}, int64(0)},
		{interval{start: 1, end: 3, step: 1}, int64(0)},
		{&list{items: []any{float64(1), float64(2), float64(3)}}, float64(0)},
	}
	for _, c := range inputs {
		m.typedLoopMode = false
		want := run(c.xs, c.seed)
		steps := m.steps
		m.typedLoopMode = true
		hits := m.typedLoopHits
		if got := run(c.xs, c.seed); !loopSame(got, want) || m.steps != steps || m.typedLoopHits != hits+1 {
			t.Fatal("dynamic iterator type failed to specialize")
		}
	}
	if m.typedLoopLowerings != 2 || m.typedLoopStructuralChecks != 1 || m.typedLoopListHits != 3 {
		t.Fatalf("unexpected caching: %+v", m.typedLoopState)
	}
}

func TestTypedNumericListFailuresAndNonNumeric(t *testing.T) {
	cases := []struct {
		name  string
		seed  any
		items []any
	}{
		{"integer overflow", int64(math.MaxInt64), []any{int64(1), int64(2)}},
		{"float overflow", math.MaxFloat64, []any{math.MaxFloat64, float64(1)}},
		{"nonfinite list item", float64(0), []any{float64(1), math.Inf(1)}},
		{"mixed numeric", int64(0), []any{int64(1), float64(2)}},
		{"empty", int64(0), nil},
		{"non-numeric first", int64(0), []any{true, false}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			m, run := typedLoopRunner(t, listWorkProgram)
			xs := &list{items: c.items}
			v, e := loopCapture(run, xs, c.seed)
			steps := m.steps
			m.typedLoopMode = true
			got, err := loopCapture(run, xs, c.seed)
			if !loopSame(got, v) || !reflect.DeepEqual(err, e) || m.steps != steps || m.typedLoopListHits != 0 || xs.iterating != 0 {
				t.Fatalf("changed fallback: %v %v vs %v %v", got, err, v, e)
			}
		})
	}
}

func TestTypedNumericListMutationFallsBack(t *testing.T) {
	for _, body := range []string{"xs[0] = xs[0] + 1; total += value", "list.Append(xs, 1)"} {
		t.Run(body, func(t *testing.T) {
			m, run := typedLoopRunner(t, "pkg main\nimport collections/list\nfun Work(xs) { let total = 0; for value := xs { "+body+" }; ret total }\n")
			first := &list{items: []any{int64(1), int64(2), int64(3)}}
			second := &list{items: append([]any(nil), first.items...)}
			want, fail := loopCapture(run, first)
			steps := m.steps
			m.typedLoopMode = true
			got, err := loopCapture(run, second)
			if !loopSame(got, want) || !reflect.DeepEqual(err, fail) || m.steps != steps || !reflect.DeepEqual(first.items, second.items) || m.typedLoopListHits != 0 || second.iterating != 0 {
				t.Fatal("mutation behavior changed")
			}
			if m.typedLoopStructuralChecks != 1 || m.typedLoopLowerings != 0 {
				t.Fatal("expected structural rejection")
			}
		})
	}
}

func TestTypedNumericListThreshold(t *testing.T) {
	m, run := typedLoopRunner(t, listWorkProgram)
	m.typedLoopMode = true
	m.typedLoopBypassThreshold = false
	for _, n := range []int{0, typedLoopMinIterations - 1, typedLoopMinIterations, typedLoopMinIterations + 1} {
		xs := &list{items: make([]any, n)}
		for i := range xs.items {
			xs.items[i] = int64(i + 1)
		}
		want := int64(n * (n + 1) / 2)
		if got := run(xs, int64(0)); got != want {
			t.Fatal("wrong sum")
		}
		if n < typedLoopMinIterations && (len(m.typedLoopPlans) != 0 || m.typedLoopListHits != 0) {
			t.Fatal("short list triggered planning")
		}
	}
	if m.typedLoopListHits != 2 || m.typedLoopLowerings != 1 {
		t.Fatalf("unexpected threshold state: %+v", m.typedLoopState)
	}
}

func listExampleRunner(tb testing.TB) (*machine, func(*list) any) {
	tb.Helper()
	entry, err := filepath.Abs(filepath.Join("..", "examples", "compound_assignment", "main.nutria"))
	if err != nil {
		tb.Fatal(err)
	}
	m := &machine{}
	root, _ := m.preparePackage(entry, io.Discard, false)
	fn := root.funcs["total"]
	if fn == nil {
		tb.Fatal("missing unchanged total example")
	}
	return m, func(xs *list) any {
		m.steps, m.written = 0, 0
		return m.call(fn, fn.decl.Name.At, []any{xs})
	}
}

func BenchmarkTypedNumericList(b *testing.B) {
	for _, n := range []int{32, 64, 20000} {
		for _, mode := range []string{"Interpreter", "GatedCold", "GatedWarm"} {
			b.Run(fmt.Sprintf("ExampleTotal/N%d/%s", n, mode), func(b *testing.B) {
				m, run := listExampleRunner(b)
				xs := &list{items: make([]any, n)}
				for i := range xs.items {
					xs.items[i] = int64(i + 1)
				}
				want := run(xs)
				steps := m.steps
				m.typedLoopMode = mode != "Interpreter"
				if mode == "GatedWarm" {
					run(xs)
				}
				hits := m.typedLoopListHits
				b.ReportAllocs()
				b.ResetTimer()
				var got any
				for i := 0; i < b.N; i++ {
					if mode == "GatedCold" {
						m.typedLoopPlans = nil
					}
					got = run(xs)
				}
				b.StopTimer()
				if got != want || m.steps != steps {
					b.Fatal("value/budget mismatch")
				}
				if m.typedLoopMode && n >= typedLoopMinIterations && m.typedLoopListHits-hits != b.N {
					b.Fatal("list did not specialize")
				}
				b.ReportMetric(float64(steps), "steps/op")
				b.ReportMetric(float64(m.typedLoopListHits-hits)/float64(b.N), "hits/op")
			})
		}
	}
}

func BenchmarkTypedNumericListMixedLate(b *testing.B) {
	const n = 20000
	for _, mode := range []string{"Interpreter", "Gated"} {
		b.Run(mode, func(b *testing.B) {
			m, run := typedLoopRunner(b, `pkg main
fun Work(xs) { let n = 0; for value := xs { n += 1 }; ret n }
`)
			xs := &list{items: make([]any, n)}
			for i := range xs.items {
				xs.items[i] = int64(i)
			}
			xs.items[n-1] = "late mismatch"
			want := run(xs)
			steps := m.steps
			m.typedLoopMode = mode == "Gated"
			m.typedLoopBypassThreshold = false
			run(xs)
			b.ReportAllocs()
			b.ResetTimer()
			var got any
			for i := 0; i < b.N; i++ {
				got = run(xs)
			}
			b.StopTimer()
			if got != want || m.steps != steps || m.typedLoopListHits != 0 || xs.iterating != 0 {
				b.Fatal("mixed fallback parity failed")
			}
		})
	}
}

func TestTypedNumericListCancellationAndLowBudget(t *testing.T) {
	m, run := typedLoopRunner(t, listWorkProgram)
	xs := &list{items: make([]any, 128)}
	for i := range xs.items {
		xs.items[i] = int64(1)
	}
	m.typedLoopMode = true
	m.typedLoopBypassThreshold = false
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	m.embedded = &embeddedRun{ctx: ctx, done: ctx.Done()}
	if got := run(xs, int64(0)); got != int64(128) || m.typedLoopListHits != 0 {
		t.Fatal("cancellable run specialized")
	}
	cancel()
	_, err := loopCapture(run, xs, int64(0))
	if _, ok := err.(embeddedCancellation); !ok {
		t.Fatalf("expected cancellation: %v", err)
	}
	m.embedded = nil
	m.stepBudgetDelta = 10 - DefaultRunSteps
	m.typedLoopMode = false
	_, want := loopCapture(run, xs, int64(0))
	steps := m.steps
	m.typedLoopMode = true
	_, got := loopCapture(run, xs, int64(0))
	if !reflect.DeepEqual(want, got) || m.steps != steps || m.typedLoopListHits != 0 || xs.iterating != 0 {
		t.Fatal("low budget fallback changed behavior")
	}
}

func BenchmarkTypedNumericFloatList(b *testing.B) {
	const n = 20000
	for _, mode := range []string{"Interpreter", "GatedCold", "GatedWarm"} {
		b.Run(mode, func(b *testing.B) {
			m, run := typedLoopRunner(b, listWorkProgram)
			xs := &list{items: make([]any, n)}
			for i := range xs.items {
				xs.items[i] = float64(i) * 0.125
			}
			args := []any{xs, float64(0)}
			want := run(args...)
			steps := m.steps
			m.typedLoopMode = mode != "Interpreter"
			m.typedLoopBypassThreshold = false
			if mode == "GatedWarm" {
				run(args...)
			}
			hits := m.typedLoopListHits
			b.ReportAllocs()
			b.ResetTimer()
			var got any
			for i := 0; i < b.N; i++ {
				if mode == "GatedCold" {
					m.typedLoopPlans = nil
				}
				got = run(args...)
			}
			b.StopTimer()
			if !loopSame(want, got) || m.steps != steps {
				b.Fatal("Float list parity failed")
			}
			b.ReportMetric(float64(steps), "steps/op")
			b.ReportMetric(float64(m.typedLoopListHits-hits)/float64(b.N), "hits/op")
		})
	}
}

// Use the same 1024 copies of the shipped three-order fixture as the
// representative application benchmark. Compare the actual unchanged
// reduction, pre-extracted amounts, and extraction plus numeric reduction.
func BenchmarkTypedNumericListSalesReduction(b *testing.B) {
	raw, err := os.ReadFile(filepath.Join("..", "examples", "sales_report", "orders.json"))
	if err != nil {
		b.Fatal(err)
	}
	var source []struct {
		Item  string `json:"item"`
		Cents int64  `json:"cents"`
	}
	if err = json.Unmarshal(raw, &source); err != nil {
		b.Fatal(err)
	}
	orders, amounts := &list{}, &list{}
	for i := 0; i < 1024; i++ {
		for _, x := range source {
			record := newOrdered(false)
			record.put("item", x.Item)
			record.put("cents", x.Cents)
			orders.items = append(orders.items, record)
			amounts.items = append(amounts.items, x.Cents)
		}
	}
	const want int64 = 2046976
	for _, variant := range []string{"DirectOrderTotal", "PreExtractedAmounts", "ExtractThenReduce"} {
		for _, mode := range []string{"Interpreter", "GatedWarm"} {
			b.Run(variant+"/"+mode, func(b *testing.B) {
				var m *machine
				var run func() any
				switch variant {
				case "DirectOrderTotal":
					m = &machine{}
					entry, err := filepath.Abs(filepath.Join("..", "examples", "sales_report", "report", "total.nutria"))
					if err != nil {
						b.Fatal(err)
					}
					pkg, _ := m.preparePackage(entry, io.Discard, false)
					fn := pkg.funcs["Total"]
					run = func() any { m.steps, m.written = 0, 0; return m.call(fn, fn.decl.Name.At, []any{orders}) }
				case "PreExtractedAmounts":
					var call func(*list) any
					m, call = listExampleRunner(b)
					run = func() any { return call(amounts) }
				case "ExtractThenReduce":
					var call func(...any) any
					m, call = typedLoopRunner(b, `pkg main
import collections/list
fun Work(orders) {
    let amounts = []
    for order := orders { list.Append(amounts, order["cents"]) }
    let total = 0
    for value := amounts { total += value }
    ret total
}
`)
					m.typedLoopBypassThreshold = false
					run = func() any { return call(orders) }
				}
				if run() != want {
					b.Fatal("fixture total mismatch")
				}
				steps := m.steps
				m.typedLoopMode = mode == "GatedWarm"
				if run() != want || m.steps != steps {
					b.Fatal("initial parity failed")
				}
				hits := m.typedLoopListHits
				b.ReportAllocs()
				b.ResetTimer()
				var got any
				for i := 0; i < b.N; i++ {
					got = run()
				}
				b.StopTimer()
				if got != want || m.steps != steps {
					b.Fatal("parity failed")
				}
				b.ReportMetric(float64(steps), "steps/op")
				b.ReportMetric(float64(m.typedLoopListHits-hits)/float64(b.N), "hits/op")
			})
		}
	}
}

func TestTypedNumericListAllScalarOperations(t *testing.T) {
	for _, c := range []struct {
		name, body string
		seed       any
		items      []any
	}{
		{"integer branches and arithmetic", "if value % 2 == 0 { total = (total + value) * 2; total /= 2 } else { total -= value }; total %= 17", int64(5), []any{int64(1), int64(2), int64(3), int64(4)}},
		{"float branches and arithmetic", "if value > 1.0 { total = (total + value) * 0.5; total /= 2.0 } else { total -= value }", float64(3.5), []any{float64(0.5), float64(2), float64(1), float64(4)}},
		{"comparisons and bool locals", "flag = value == 2; if flag { total += value }", int64(0), []any{int64(1), int64(2), int64(3), int64(2)}},
	} {
		t.Run(c.name, func(t *testing.T) {
			m, run := typedLoopRunner(t, "pkg main\nfun Work(xs,seed) { let total = seed; let flag = false; for value := xs { "+c.body+" }; ret total }\n")
			xs := &list{items: c.items}
			want := run(xs, c.seed)
			steps := m.steps
			m.typedLoopMode = true
			if got := run(xs, c.seed); !loopSame(got, want) || m.steps != steps || m.typedLoopListHits != 1 {
				t.Fatal("list arithmetic did not specialize or changed result")
			}
			for limit := 0; limit <= steps+1; limit++ {
				m.stepBudgetDelta = limit - DefaultRunSteps
				m.typedLoopMode = false
				want, fail := loopCapture(run, xs, c.seed)
				n := m.steps
				m.typedLoopMode = true
				got, err := loopCapture(run, xs, c.seed)
				if !loopSame(got, want) || !reflect.DeepEqual(err, fail) || m.steps != n {
					t.Fatalf("budget %d changed behavior", limit)
				}
			}
		})
	}
}

func TestTypedNumericListIndexedTraversalFallsBack(t *testing.T) {
	m, run := typedLoopRunner(t, "pkg main\nfun Work(xs) { let total = 0; for i, x := xs { total += i + x }; ret total }\n")
	xs := &list{items: []any{int64(1), int64(2), int64(3)}}
	want := run(xs)
	steps := m.steps
	m.typedLoopMode = true
	if got := run(xs); got != want || m.steps != steps || m.typedLoopListHits != 0 {
		t.Fatal("indexed fallback changed behavior")
	}
}
