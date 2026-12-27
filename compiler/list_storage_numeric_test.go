//go:build nutria_experimental_numeric_storage

package compiler

import (
	"errors"
	"fmt"
	"github.com/nutria-lang/nutriac/token"
	"io"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestCompactListAliasingAndCopies(t *testing.T) {
	xs := newNumericList(loopInt, []uint64{1, 2, 3})
	alias := xs
	xs.replace(1, int64(9))
	if alias.item(1) != int64(9) || alias.rawNumbers() == nil {
		t.Fatal("compatible write")
	}
	xs.appendItem(int64(4))
	if xs.popLast() != int64(4) {
		t.Fatal("raw pop")
	}
	slice, reverse := xs.sliceCopy(0, 2), xs.reverseCopy()
	slice.replace(0, int64(7))
	reverse.replace(0, int64(8))
	if xs.item(0) != int64(1) || xs.item(2) != int64(3) {
		t.Fatal("copy aliased source")
	}
	xs.replace(1, 9.0)
	if alias.rawNumbers() != nil || alias.item(1) != 9.0 || alias.length() != 3 {
		t.Fatal("demotion lost identity or type")
	}
	f := newNumericList(loopFloat, []uint64{math.Float64bits(math.Copysign(0, -1)), math.Float64bits(10.0)})
	if !math.Signbit(f.item(0).(float64)) {
		t.Fatal("signed zero lost")
	}
	f.appendItem(int64(10))
	if f.rawNumbers() != nil || !math.Signbit(f.item(0).(float64)) || f.item(2) != int64(10) {
		t.Fatal("float demotion")
	}
}

func TestCompactDemotionAppendCapacity(t *testing.T) {
	for _, capacity := range []int{0, 3, 8, 64, 65, 256, 1024, 53940} {
		length := capacity
		if capacity == 8 {
			length = 3
		}
		bits := make([]uint64, length, capacity)
		for i := range bits {
			bits[i] = uint64(i) + 9007199254740993
		}
		xs := newNumericList(loopInt, bits)
		alias := xs
		reference := &list{boxed: make([]any, length, capacity)}
		for i, bit := range bits {
			reference.boxed[i] = int64(bit)
		}
		reference.appendItem("mixed")
		xs.appendItem("mixed")
		if xs.rawNumbers() != nil || alias.length() != length+1 ||
			alias.capacity() != reference.capacity() || alias.item(length) != "mixed" {
			t.Fatalf("capacity %d, append demotion length/cap/alias: %d/%d; boxed cap %d", capacity, alias.length(), alias.capacity(), reference.capacity())
		}
		for i, bit := range bits {
			if alias.item(i) != int64(bit) {
				t.Fatal("lost integer bits")
			}
		}
	}
	bits := make([]uint64, 2, 8)
	bits[0] = math.Float64bits(math.Copysign(0, -1))
	bits[1] = math.Float64bits(2.5)
	xs := newNumericList(loopFloat, bits)
	xs.replace(1, int64(7))
	if xs.capacity() != 8 || xs.rawNumbers() != nil || !math.Signbit(xs.item(0).(float64)) || xs.item(1) != int64(7) {
		t.Fatal("replace demotion changed capacity or signed zero")
	}
}

// The state meter charges capacity, not just length. Use actual Go boxed
// append as the oracle, including platform/toolchain-specific growth factors.
func TestCompactDemotionREPLBudgetParity(t *testing.T) {
	raw := newNumericList(loopInt, make([]uint64, 64))
	boxed := &list{boxed: make([]any, 64)}
	for i := range boxed.boxed {
		boxed.boxed[i] = int64(0)
	}
	raw.appendItem("mixed")
	boxed.appendItem("mixed")
	// Local names, list header/capacity and the String payload all count.
	listCost := 32 + 24*boxed.capacity() + 16 + len("mixed")
	overhead := 32 + len("xs") + 32 + len("padding") + 16
	padding := strings.Repeat("x", replStateLimit-overhead-listCost+1)
	for _, tc := range []struct {
		pad  string
		fits bool
	}{
		{padding[:len(padding)-1], true}, {padding, false},
	} {
		want := replStateFits(map[string]any{"xs": boxed, "padding": tc.pad}, nil)
		got := replStateFits(map[string]any{"xs": raw, "padding": tc.pad}, nil)
		if want != tc.fits || got != want {
			t.Fatalf("boundary fits: raw=%v boxed=%v expected=%v; caps %d/%d", got, want, tc.fits, raw.capacity(), boxed.capacity())
		}
	}
}

func TestCompactREPLStateAccounting(t *testing.T) {
	// Even though compact storage consumes less physical space, the same
	// logical capacity and distinct-container accounting must be enforced.
	for _, capacity := range []int{64, replStateLimit/24 + 1} {
		xs := newNumericList(loopInt, make([]uint64, 1, capacity))
		boxed := &list{boxed: make([]any, 1, capacity)}
		boxed.boxed[0] = int64(0)
		got := replStateFits(map[string]any{"xs": xs, "alias": xs}, nil)
		want := replStateFits(map[string]any{"xs": boxed, "alias": boxed}, nil)
		if got != want || got != (capacity == 64) {
			t.Fatalf("capacity %d: compact=%v boxed=%v", capacity, got, want)
		}
	}
	xs := newNumericList(loopFloat, []uint64{math.Float64bits(1.5)})
	var meter replStateMeter
	meter.budget = replStateLimit
	meter.seen = make(map[any]struct{})
	meter.visit(xs)
	if len(meter.stack) != 0 || meter.budget != replStateLimit-32-24 {
		t.Fatal("raw scalar collection must be charged without traversal")
	}
	meter.visit(xs)
	if meter.budget != replStateLimit-32-24 {
		t.Fatal("charged alias twice")
	}
	nested := &list{boxed: []any{xs}}
	if !replStateFits(map[string]any{"nested": nested}, nil) {
		t.Fatal("small nested raw list")
	}
	xs.appendItem(strings.Repeat("a", replStateLimit))
	if xs.rawNumbers() != nil || replStateFits(map[string]any{"nested": nested}, nil) {
		t.Fatal("demoted boxed list must count retained reference payloads")
	}
}

// Both review witnesses require a compact List to enter a public REPL.
// The only origin producers are script-only. Exercise actual prompt
// submissions for JSON, numeric Map, Slice, Reverse and Filter.
func TestCompactREPLPublicProducersStayBoxed(t *testing.T) {
	r, err := NewREPL(t.TempDir(), io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{"import enc/json", "import collections/list"} {
		if err = r.Eval(line); err != nil {
			t.Fatal(err)
		}
	}
	for _, definition := range []string{"fun Identity(x: Int) Int { return x }", "fun Positive(x: Int) Bool { return x > 0 }"} {
		if incomplete, err := r.SubmitInteractive(definition, "=> ", nil); incomplete || err != nil {
			t.Fatal(incomplete, err)
		}
	}
	data := "[" + strings.Repeat("1,", 64) + "1]"
	lines := []string{fmt.Sprintf("let decoded = json.Loads(%q)", data)}
	names := []string{"decoded", "sliced", "reversed"}
	source := "decoded"
	if parallelExperimentEnabled {
		lines = append(lines, "let mapped = list.Map(decoded, Identity)", "let filtered = list.Filter(mapped, Positive)")
		names = append(names, "mapped", "filtered")
		source = "mapped"
	}
	lines = append(lines, "let sliced = list.Slice("+source+", 0, 65)", "let reversed = list.Reverse("+source+")")
	for _, line := range lines {
		if err = r.Eval(line); err != nil {
			t.Fatal(line, err)
		}
	}
	for _, name := range names {
		xs, ok := r.frame.scopes[0][name].(*list)
		if !ok || xs.rawNumbers() != nil || xs.length() != 65 {
			t.Fatalf("%s escaped boxed REPL storage", name)
		}
	}
}

// Compare prompt-level outcomes to the actual boxed growth/copy policies at
// exactly the retained-state boundary. The padding is a normal String inserted
// by the test harness; no compact or otherwise inaccessible value is injected.
func TestCompactREPLPublicBudgetParity(t *testing.T) {
	for _, operation := range []string{"append", "slice"} {
		for _, delta := range []int{0, 1} {
			t.Run(fmt.Sprintf("%s/%d", operation, delta), func(t *testing.T) {
				r, err := NewREPL(t.TempDir(), io.Discard)
				if err != nil {
					t.Fatal(err)
				}
				for _, line := range []string{"import enc/json", "import collections/list", fmt.Sprintf("let xs = json.Loads(%q)", "["+strings.Repeat("1,", 64)+"1]")} {
					if err = r.Eval(line); err != nil {
						t.Fatal(line, err)
					}
				}
				locals := r.frame.scopes[0]
				xs := locals["xs"].(*list)
				if xs.rawNumbers() != nil {
					t.Fatal("REPL JSON escaped boxed storage")
				}
				oldCap := xs.capacity()
				// Account for module imports, local names, list headers/slot
				// capacities and the padding String's own header.
				total := 32 + len("xs") + 32 + 24*oldCap + 32 + len("padding") + 16
				for name := range r.frame.fn.imports {
					total += 1024 + len(name)
				}
				var line string
				var expected int
				if operation == "append" {
					expected = cap(append(make([]any, xs.length(), oldCap), int64(7)))
					total += 24 * (expected - oldCap)
					line = "let _ = list.Append(xs, 7)"
				} else {
					expected = cap(append([]any(nil), xs.boxed...))
					total += 32 + len("copy") + 32 + 24*expected
					line = "let copy = list.Slice(xs, 0, 65)"
				}
				locals["padding"] = strings.Repeat("p", replStateLimit-total+delta)
				err = r.Eval(line)
				if delta == 1 {
					if !errors.Is(err, ErrREPLStateLimit) || !r.closed {
						t.Fatalf("expected fatal over-budget error: %v", err)
					}
					return
				}
				if err != nil || r.closed {
					t.Fatalf("exact capacity boundary rejected: %v", err)
				}
				got := locals["xs"].(*list)
				if operation == "slice" {
					got = locals["copy"].(*list)
				}
				if got.rawNumbers() != nil || got.capacity() != expected {
					t.Fatalf("got cap %d expected boxed %d", got.capacity(), expected)
				}
			})
		}
	}
}

func TestCompactJSONParity(t *testing.T) {
	m := machine{loaded: map[string]*module{}}
	at := token.Pos{}
	for _, data := range []string{
		"[" + strings.Repeat("12345,", 90) + "-9223372036854775808]",
		"[" + strings.Repeat("12345,", 90) + "9223372036854775808]",
		"[9223372036854775808," + strings.Repeat("12345,", 90) + "2]",
		"[" + strings.Repeat("12345,", 90) + "-0.0]",
	} {
		for _, budget := range []int{0, 1, 91, 92, 1000} {
			m.steps = 0
			m.stepBudgetDelta = budget - DefaultRunSteps
			oracle := machine{stepBudgetDelta: m.stepBudgetDelta}
			want, err := captureJSON91(func() any { return referenceJSONDecode(&oracle, at, []byte(data)) })
			got, gotErr := captureJSON91(func() any { return m.decodeJSON(at, []byte(data)) })
			if !reflect.DeepEqual(err, gotErr) || m.steps != oracle.steps {
				t.Fatalf("decode mismatch %v %v %d %d", err, gotErr, m.steps, oracle.steps)
			}
			if err == nil && !sameListResult(want.(*list), got.(*list)) {
				t.Fatal("values mismatch")
			}
			if err == nil && !strings.Contains(data, ".") && got.(*list).rawNumbers() == nil {
				t.Fatal("expected raw integer backing")
			}
		}
	}
	// Same output and charged checkpoints even if the nested budget fails.
	for _, raw := range []*list{
		newNumericList(loopInt, []uint64{0, 1, 9007199254740993}),
		newNumericList(loopFloat, []uint64{math.Float64bits(math.Copysign(0, -1)), math.Float64bits(10), math.Float64bits(2.5)}),
	} {
		for _, budget := range []int{0, 1, 2, 3, 4, 100} {
			next, ref := machine{stepBudgetDelta: budget - DefaultRunSteps}, machine{stepBudgetDelta: budget - DefaultRunSteps}
			want, e := captureJSON91(func() any { return ref.encodeJSON(at, &list{boxed: raw.boxedView()}) })
			got, g := captureJSON91(func() any { return next.encodeJSON(at, raw) })
			if !reflect.DeepEqual(want, got) || !reflect.DeepEqual(e, g) || ref.steps != next.steps {
				t.Fatalf("encode %v %v %v %v %d/%d", want, got, e, g, ref.steps, next.steps)
			}
		}
	}
}

// The differential test helpers must compare and encode logical values, not
// the physical backing. Verify both directions and a deliberately different
// compact list, so an empty boxed slice can never pass as an oracle match.
func TestCompactJSONDifferentialOracles(t *testing.T) {
	ints := newNumericList(loopInt, []uint64{1, 9007199254740993})
	different := newNumericList(loopInt, []uint64{2, 9007199254740993})
	boxed := &list{boxed: []any{int64(1), int64(9007199254740993)}}
	if !equalJSON91(ints, boxed) || !equalJSON91(boxed, ints) ||
		equalJSON91(ints, different) || equalJSON91(ints, &list{}) {
		t.Fatal("JSON equality oracle ignored compact values")
	}
	negZero := math.Copysign(0, -1)
	floats := newNumericList(loopFloat, []uint64{math.Float64bits(negZero), math.Float64bits(2.5)})
	if !equalJSON91(floats, &list{boxed: []any{negZero, 2.5}}) ||
		equalJSON91(floats, &list{boxed: []any{0.0, 2.5}}) {
		t.Fatal("JSON equality oracle lost Float bits")
	}
	nested := &list{boxed: []any{ints, floats}}
	if !equalJSON91(nested, &list{boxed: []any{boxed, &list{boxed: []any{negZero, 2.5}}}}) {
		t.Fatal("JSON equality oracle lost nested compact values")
	}
	var ref machine
	if got := legacyEncodeJSON(&ref, token.Pos{}, ints); got != "[1,9007199254740993]" || ref.steps != 3 {
		t.Fatalf("legacy encoder ignored compact values or steps: %q / %d", got, ref.steps)
	}
	for _, v := range []*list{ints, floats, nested} {
		for _, budget := range []int{0, 1, 2, 3, 4, 6, 7, 100} {
			assertJSONEncodeParity(t, v, budget)
		}
	}
}

func TestCompactListGuestIteration(t *testing.T) {
	source := `pkg main
fun Main() {}
fun Work(xs) {
    let alias = xs
    let observed = ""
    for x := xs {
        if x == 1 { alias[1] = "changed" }
        if x == "changed" { observed = "yes" }
    }
    return observed
}`
	path := filepath.Join(t.TempDir(), "main.nutria")
	if err := os.WriteFile(path, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	var m machine
	pkg, at := m.preparePackage(path, io.Discard, false)
	fn := pkg.funcs["Work"]
	xs := newNumericList(loopInt, []uint64{1, 2, 3})
	got := m.call(fn, at, []any{xs})
	if got != "yes" || xs.rawNumbers() != nil || xs.item(1) != "changed" {
		t.Fatalf("mutation during iteration: %v", got)
	}
}

func TestCompactRawLoopParity(t *testing.T) {
	for _, tc := range []struct {
		kind loopType
		bits []uint64
		op   loopFastOp
	}{
		{loopInt, []uint64{1, 2, 3}, fastIntAdd},
		{loopInt, []uint64{math.MaxInt64, 1}, fastIntAdd},
		{loopFloat, []uint64{math.Float64bits(-0.25), math.Float64bits(0.75)}, fastFloatAdd},
		{loopFloat, []uint64{math.Float64bits(math.MaxFloat64), math.Float64bits(math.MaxFloat64)}, fastFloatAdd},
	} {
		x := newNumericList(tc.kind, tc.bits)
		sum := loopFastInstruction{op: tc.op, a: 1, b: 0, dst: 1, steps: 3}
		p := loopFastPlan{code: []loopFastInstruction{{op: fastCharge, steps: 3}, sum}}
		for _, budget := range []int64{0, 3, 6, 9, 100} {
			var a, b [loopMaxRegisters]uint64
			u, ok := executeListSum(&a, sum, x.boxedView(), budget)
			v, yes := executeRawListSum(&b, sum, tc.bits, budget)
			if u != v || ok != yes || ok && a != b {
				t.Fatal("raw sum mismatch")
			}
			a, b = [loopMaxRegisters]uint64{}, [loopMaxRegisters]uint64{}
			u, ok = p.executeList(&a, 0, x.boxedView(), tc.kind, budget)
			v, yes = p.executeRawList(&b, 0, tc.bits, tc.kind, budget)
			if u != v || ok != yes || ok && a != b {
				t.Fatal("raw IR mismatch")
			}
		}
	}
}
