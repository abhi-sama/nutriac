//go:build nutria_experimental_typed_json

package compiler

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/nutria-lang/nutriac/token"
)

func TestTypedJSONEncodeGuestRoundTrip(t *testing.T) {
	body := fmt.Sprintf(`
fun Main() {
    let r = wire.Decode(wire.Parse(%q), Report)
    let encoded = wire.Encode(r, Report)
    Println(encoded)
    let again = wire.Decode(wire.Parse(encoded), Report)
    Println(again.findings[0].line)
    Println(again.findings[0].severity)
    Println(wire.Encode(again, Report) == encoded)
    Println(wire.Encode({"z": 2, "a": 1}, Dict[String,Int]))
    Println(result.Value(wire.TryEncode(null, Int?)))
    Println(result.Ok(wire.TryEncode("bad", Int)))
    Println(result.Details(wire.TryEncode("bad", Int))["errors"][0]["start"])
}
`, goodReport)
	got, err := runTypedJSONGuest(t, typedFindingSource+body)
	want := "{\"findings\":[{\"title\":\"x\",\"line\":9007199254740993,\"severity\":\"High\",\"confidence\":0.1,\"tags\":[\"a\",\"b\"],\"counts\":{\"n\":1}}],\"note\":null}\n9007199254740993\nSeverity.High\ntrue\n{\"z\":2,\"a\":1}\nnull\nfalse\n-1\n"
	if err != nil || got != want {
		t.Fatalf("got %q err=%v want %q", got, err, want)
	}
}

func TestTypedJSONEncodeInvalidMutation(t *testing.T) {
	body := fmt.Sprintf(`
fun Main() {
    let r = wire.Decode(wire.Parse(%q), Report)
    list.Append(r.findings[0].tags, 1)
    let attempt = wire.TryEncode(r, Report)
    Println(result.Ok(attempt))
    Println(result.Details(attempt)["errors"][0]["path"])
    Println(result.Details(attempt)["errors"][0]["code"])
    let _ = wire.Encode(r, Report)
}`, goodReport)
	out, err := runTypedJSONGuest(t, typedFindingSource+body)
	var d *token.Diagnostic
	if out != "false\n/findings/0/tags/2\nwrong_kind\n" || !errors.As(err, &d) || d.Code != token.InvalidJSONShape || len(d.Details) != 1 || !strings.Contains(d.Details[0], "/findings/0/tags/2") {
		t.Fatalf("%q %v", out, err)
	}
	// The static operand is a declaration, never a first-class runtime value.
	for _, bad := range []string{
		`let _ = wire.Encode(1, List)`,
		`let _ = wire.TryEncode(1, Unknown)`,
		`let _ = wire.Encode`,
		`let _ = wire.Encode(1, "Int")`,
		`let _ = wire.Encode(1)`,
	} {
		if _, err := runTypedJSONGuest(t, typedFindingSource+"fun Main(){ "+bad+" }"); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
}

func TestTypedJSONEncodeExactNumbers(t *testing.T) {
	at := token.Pos{}
	for _, bits := range []uint64{0, 1, math.Float64bits(math.MaxFloat64), math.Float64bits(-math.MaxFloat64), 1 << 63, math.Float64bits(0.1), math.Float64bits(9007199254740992), math.Float64bits(math.SmallestNonzeroFloat64)} {
		x := math.Float64frombits(bits)
		m := &machine{}
		s := &typedJSONShape{kind: "Float"}
		raw := encodeTypedJSONCall(false)(m, at, []any{x, s}).(string)
		doc := parseDocument(m, at, raw)
		got := decodeDocumentCall(false)(m, at, []any{doc, s}).(float64)
		if math.Float64bits(got) != bits {
			t.Fatalf("%016x → %s → %016x", bits, raw, math.Float64bits(got))
		}
	}
	for _, i := range []int64{0, -1, math.MinInt64, math.MaxInt64, 9007199254740993} {
		m := &machine{}
		s := &typedJSONShape{kind: "Int"}
		raw := encodeTypedJSONCall(false)(m, at, []any{i, s}).(string)
		if got := decodeDocumentCall(false)(m, at, []any{parseDocument(m, at, raw), s}); got != i {
			t.Fatalf("%d -> %s -> %v", i, raw, got)
		}
	}
	for _, x := range []float64{math.Inf(-1), math.Inf(1), math.NaN()} {
		r := encodeTypedJSONCall(true)(&machine{}, at, []any{x, &typedJSONShape{kind: "Float"}}).(inputResult)
		if r.failure == nil || r.failure.details.code != "number_not_representable" || r.value != nil {
			t.Fatal(r)
		}
	}
	for _, tc := range []struct {
		v      any
		target string
	}{{int64(1), "Float"}, {float64(1), "Int"}, {"1", "Int"}, {nil, "Int"}} {
		r := encodeTypedJSONCall(true)(&machine{}, at, []any{tc.v, &typedJSONShape{kind: tc.target}}).(inputResult)
		if r.failure == nil || r.failure.details.code != "wrong_kind" || r.value != nil {
			t.Fatal(r)
		}
	}
}

func TestTypedJSONEncodeStringsAndKeys(t *testing.T) {
	at := token.Pos{}
	str := &typedJSONShape{kind: "String"}
	dict := &typedJSONShape{kind: "Dict", elem: str}
	s := "a\x00\b\f\t\r\n\"\\<&>\u2028\u2029é🙂"
	m := &machine{}
	raw := encodeTypedJSONCall(false)(m, at, []any{s, str}).(string)
	if !json.Valid([]byte(raw)) || !strings.Contains(raw, `\u0000`) || !strings.Contains(raw, `\u003c`) {
		t.Fatal(raw)
	}
	if got := decodeDocumentCall(false)(m, at, []any{parseDocument(m, at, raw), str}); got != s {
		t.Fatalf("%q != %q", got, s)
	}
	bad := string([]byte{0xff})
	invalid := newOrdered(false)
	invalid.put("a/~", bad)
	invalid.put(int64(1), "x")
	invalid.put(bad, "x")
	r := encodeTypedJSONCall(true)(&machine{}, at, []any{invalid, dict}).(inputResult)
	if r.failure == nil || r.value != nil || r.failure.details.path != "/a~1~0" || r.failure.details.code != "invalid_utf8" || len(r.failure.moreDetails) != 2 || r.failure.moreDetails[0].code != "invalid_key" || r.failure.moreDetails[1].code != "invalid_utf8" {
		t.Fatalf("%+v", r.failure)
	}
	if r.failure.details.start != -1 || r.failure.details.end != -1 {
		t.Fatal("encode invented source offsets")
	}
}

func TestTypedJSONEncodeAggregatesAndSharedGraph(t *testing.T) {
	at := token.Pos{}
	s := &typedJSONShape{kind: "List", elem: &typedJSONShape{kind: "List", elem: &typedJSONShape{kind: "Int"}}}
	shared := &list{boxed: []any{int64(7)}}
	xs := &list{boxed: []any{shared, shared}}
	m := &machine{}
	raw := encodeTypedJSONCall(false)(m, at, []any{xs, s}).(string)
	if raw != "[[7],[7]]" {
		t.Fatal(raw)
	}
	decoded := decodeDocumentCall(false)(m, at, []any{parseDocument(m, at, raw), s}).(*list)
	if decoded.item(0) == decoded.item(1) {
		t.Fatal("round trip falsely promised alias preservation")
	}
	cycle := &list{boxed: make([]any, 1)}
	cycle.boxed[0] = cycle
	r := encodeTypedJSONCall(true)(&machine{}, at, []any{cycle, s}).(inputResult)
	if r.failure == nil || r.failure.details.path != "/0/0" {
		t.Fatal(r)
	}
	bad := &list{boxed: make([]any, 30)}
	r = encodeTypedJSONCall(true)(&machine{}, at, []any{bad, &typedJSONShape{kind: "List", elem: &typedJSONShape{kind: "Int"}}}).(inputResult)
	if r.failure == nil || r.value != nil || len(r.failure.moreDetails) != 15 || !r.failure.detailsTruncated || r.failure.moreDetails[14].path != "/15" {
		t.Fatal(r.failure)
	}
	pathDict := newOrdered(false)
	pathDict.put(strings.Repeat("é", 600), int64(1))
	r = encodeTypedJSONCall(true)(&machine{}, at, []any{pathDict, &typedJSONShape{kind: "Dict", elem: &typedJSONShape{kind: "String"}}}).(inputResult)
	if r.failure == nil || !r.failure.details.pathTruncated || !utf8.ValidString(r.failure.details.path) || len(r.failure.details.path) > maxDocumentPath {
		t.Fatal(r.failure)
	}
}

func TestTypedJSONEncodeLimitsAndCancellation(t *testing.T) {
	at := token.Pos{}
	str := &typedJSONShape{kind: "String"}
	m := &machine{}
	raw := encodeTypedJSONCall(false)(m, at, []any{strings.Repeat("a", sourceLimit-2), str}).(string)
	if len(raw) != sourceLimit {
		t.Fatal(len(raw))
	}
	_ = parseDocument(&machine{}, at, raw)
	// Repeated one-byte control characters expand to six output bytes each.
	for _, v := range []string{strings.Repeat("a", sourceLimit-1), strings.Repeat("\x00", sourceLimit/6+1)} {
		_, failure := captureJSON91(func() any { return encodeTypedJSONCall(true)(&machine{}, at, []any{v, str}) })
		if d, ok := failure.(*token.Diagnostic); !ok || d.Code != token.JSONDocumentLimit {
			t.Fatalf("wanted fatal output limit, got %v", failure)
		}
	}
	listShape := &typedJSONShape{kind: "List", elem: &typedJSONShape{kind: "Int"}}
	vals := make([]any, maxDocumentTokens)
	for i := range vals {
		vals[i] = int64(0)
	}
	_, failure := captureJSON91(func() any {
		return encodeTypedJSONCall(true)(&machine{stepBudgetDelta: 10 * DefaultRunSteps}, at, []any{&list{boxed: vals}, listShape})
	})
	if d, ok := failure.(*token.Diagnostic); !ok || d.Code != token.JSONDocumentLimit {
		t.Fatalf("token limit: %v", failure)
	}
	// The exact token ceiling remains parseable under a sufficient caller budget.
	m = &machine{stepBudgetDelta: 10 * DefaultRunSteps}
	raw = encodeTypedJSONCall(false)(m, at, []any{&list{boxed: vals[:len(vals)-1]}, listShape}).(string)
	if doc := parseDocument(&machine{stepBudgetDelta: 10 * DefaultRunSteps}, at, raw); doc.tokens.count != maxDocumentTokens {
		t.Fatal(doc.tokens.count)
	}
	m = &machine{}
	args := []any{"abc<🙂", str}
	encodeTypedJSONCall(false)(m, at, args)
	cost := m.steps
	m = &machine{stepBudgetDelta: cost - DefaultRunSteps}
	if r := encodeTypedJSONCall(true)(m, at, args).(inputResult); r.failure != nil || m.steps != cost {
		t.Fatal(r, m.steps, cost)
	}
	_, failure = captureJSON91(func() any {
		return encodeTypedJSONCall(true)(&machine{stepBudgetDelta: cost - 1 - DefaultRunSteps}, at, args)
	})
	if d, ok := failure.(*token.Diagnostic); !ok || d.Code != token.StepLimit {
		t.Fatal(failure)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, failure = captureJSON91(func() any {
		return encodeTypedJSONCall(true)(&machine{embedded: &embeddedRun{ctx: ctx, done: ctx.Done()}}, at, args)
	})
	if _, ok := failure.(embeddedCancellation); !ok {
		t.Fatal("TryEncode swallowed cancellation")
	}
}

func TestTypedJSONEncodeREPL(t *testing.T) {
	var out bytes.Buffer
	r, err := NewREPL(t.TempDir(), &out)
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{"import enc/json as wire", "wire.Encode([1, 2], List[Int])", "wire.Decode(wire.Parse(wire.Encode(7, Int)), Int)"} {
		if err := r.Eval(line); err != nil {
			t.Fatalf("%s: %v", line, err)
		}
	}
	if !strings.Contains(out.String(), "[1,2]") || !strings.Contains(out.String(), "7") {
		t.Fatal(out.String())
	}
}

func FuzzTypedJSONEncodeStrings(f *testing.F) {
	for _, s := range []string{"", "a\x00\b\f\n\u2028🙂", string([]byte{0xff}), "abc"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		if len(s) > 4096 {
			t.Skip()
		}
		at := token.Pos{}
		m := &machine{}
		target := &typedJSONShape{kind: "String"}
		r := encodeTypedJSONCall(true)(m, at, []any{s, target}).(inputResult)
		if !utf8.ValidString(s) {
			if r.failure == nil {
				t.Fatal("invalid UTF8 accepted")
			}
			return
		}
		if r.failure != nil {
			t.Fatal(r.failure)
		}
		raw := r.value.(string)
		var decoded string
		if err := json.Unmarshal([]byte(raw), &decoded); err != nil || decoded != s {
			t.Fatalf("independent decode %q: %v", raw, err)
		}
		if got := decodeDocumentCall(false)(m, at, []any{parseDocument(m, at, raw), target}); got != s {
			t.Fatal(got)
		}
	})
}

func FuzzTypedJSONEncodeFloat(f *testing.F) {
	for _, bits := range []uint64{0, 1, 1 << 63, math.Float64bits(math.MaxFloat64), math.Float64bits(math.NaN())} {
		f.Add(bits)
	}
	f.Fuzz(func(t *testing.T, bits uint64) {
		m := &machine{}
		at := token.Pos{}
		x := math.Float64frombits(bits)
		s := &typedJSONShape{kind: "Float"}
		r := encodeTypedJSONCall(true)(m, at, []any{x, s}).(inputResult)
		if math.IsNaN(x) || math.IsInf(x, 0) {
			if r.failure == nil {
				t.Fatal("nonfinite accepted")
			}
			return
		}
		if r.failure != nil {
			t.Fatal(r.failure)
		}
		raw := r.value.(string)
		var ref float64
		if err := json.Unmarshal([]byte(raw), &ref); err != nil || math.Float64bits(ref) != bits {
			t.Fatalf("independent Float mismatch %016x → %s → %016x: %v", bits, raw, math.Float64bits(ref), err)
		}
		if got := decodeDocumentCall(false)(m, at, []any{parseDocument(m, at, raw), s}).(float64); math.Float64bits(got) != bits {
			t.Fatal(got)
		}
	})
}

func TestTypedJSONEncodeNominalIdentity(t *testing.T) {
	src := `pkg main
import (enc/json, core/result)
record A { x: Int }
record B { x: Int }
enum First { Ready }
enum Second { Ready }
fun Main() {
    Println(result.Ok(json.TryEncode(A {x: 1}, B)))
    Println(result.Ok(json.TryEncode(First.Ready, Second)))
    Println(json.Encode(A {x: 1}, A))
    Println(json.Encode(First.Ready, First))
}`
	got, err := runTypedJSONGuest(t, src)
	if err != nil || got != "false\nfalse\n{\"x\":1}\n\"Ready\"\n" {
		t.Fatalf("%q %v", got, err)
	}
}

func TestTypedJSONEncodeVMRoundTrip(t *testing.T) {
	if !ExperimentalVMAvailable {
		t.Skip("VM not linked")
	}
	src := typedFindingSource + fmt.Sprintf(`
fun Transform(raw: String) String {
    let value=wire.Decode(wire.Parse(raw), Report)
    return wire.Encode(value,Report)
}
fun Main(){Println(Transform(%q))}
`, goodReport)
	path := source(t, t.TempDir(), "main.nutria", src)
	var ref, vm bytes.Buffer
	if err := RunWithOptions(path, &ref, RunOptions{}); err != nil {
		t.Fatal(err)
	}
	if err := RunWithOptions(path, &vm, RunOptions{ExperimentalBytecode: true}); err != nil || ref.String() != vm.String() {
		t.Fatalf("reference=%q vm=%q %v", ref.String(), vm.String(), err)
	}
}

func TestTypedJSONEncodeStrictPreflight(t *testing.T) {
	const preamble = `pkg main
import enc/json as wire
record A { x: Int }
record B { x: Int }
enum E { Ready }
enum F { Ready }
fun Maybe() Int? { return null }
fun Uncertain() { return }
`
	for _, tc := range []struct {
		body string
		bad  bool
	}{
		{`let _=wire.Encode("wrong", Int)`, true},
		{`let _=wire.Encode(1, Float)`, true},
		{`let _=wire.Encode(A{x:1}, B)`, true},
		{`let _=wire.Encode(E.Ready, F)`, true},
		{`let _=wire.Encode([1,"bad"],List[Int])`, true},
		{`let _=wire.Encode({"x":[1,"bad"]},Dict[String,List[Int]])`, true},
		{`let _=wire.Encode({1:2},Dict[String,Int])`, true},
		{`let _=wire.Encode(null,Int)`, true},
		{`let x="wrong"; let _=wire.Encode(x,Int)`, true},
		{`let _=wire.Encode(1,Int?)`, false},
		{`let _=wire.Encode(null,Int?)`, false},
		{`let _=wire.Encode([1,null],List[Int?])`, false},
		{`let _=wire.Encode(Maybe(),Int?)`, false},
		{`let _=wire.Encode(Maybe(),Int)`, false},     // nullable return not a proven kind
		{`let _=wire.Encode(Uncertain(),Int)`, false}, // unannotated return
		{`let _=wire.TryEncode("wrong",Int)`, false},
		{`let _=wire.TryEncode([1,"bad"],List[Int])`, false},
		{`let _=wire.TryEncode(E.Ready,F)`, false},
		{`let x=[1,"bad"]; let _=wire.Encode(x,List[Int])`, false}, // mutable list contents are not a static proof
	} {
		p := source(t, t.TempDir(), "main.nutria", preamble+"fun Main(){"+tc.body+" }")
		ds := Check(p, nil).Diagnostics
		if tc.bad {
			if len(ds) != 1 || ds[0].Code != token.InvalidValueType {
				t.Errorf("%s: expected N3031, got %v", tc.body, ds)
			}
		} else if len(ds) != 0 {
			t.Errorf("%s: unexpected %v", tc.body, ds)
		}
	}
}
