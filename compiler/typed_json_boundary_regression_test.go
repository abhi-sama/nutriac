//go:build nutria_experimental_typed_json

package compiler

import (
	"bytes"
	"errors"
	"math"
	"strings"
	"testing"

	"github.com/nutria-lang/nutriac/token"
)

func TestTypedJSONNullableReturnPreflight(t *testing.T) {
	for _, tc := range []struct {
		contract, body string
		bad            bool
	}{
		{"Int?", "return null", false},
		{"Int?", "return 7", false},
		{"Int?", "return", true},
		{"Int?", "return \"bad\"", true},
		{"List[Int]?", "return 1", true},
		{"List[Int]?", "return [1]", false},
	} {
		p := source(t, t.TempDir(), "main.nutria", "pkg main\nfun Get() "+tc.contract+" { "+tc.body+" }\nfun Main(){ Println(Get()) }")
		ds := Check(p, nil).Diagnostics
		if tc.bad && (len(ds) != 1 || ds[0].Code != token.ReturnContractMismatch) || !tc.bad && len(ds) != 0 {
			t.Errorf("%s %s: %v", tc.contract, tc.body, ds)
		}
	}
}

func TestTypedJSONRecordConstructionAlias(t *testing.T) {
	_, err := runTypedJSONGuest(t, `pkg main
import collections/list
record R { ids: List[Int], count: Int }
fun Change(xs: List) Int { list.Append(xs, "bad"); return 1 }
fun Main() {
    let xs = [1]
    let r = R { ids: xs, count: 1 + Change(xs) }
    Println(r.ids)
}`)
	var d *token.Diagnostic
	if !errors.As(err, &d) || d.Code != token.ContractMismatch {
		t.Fatalf("expected field contract diagnostic, got %v", err)
	}
}

func TestTypedJSONLongFloatCancellation(t *testing.T) {
	zeros := strings.Repeat("0", 100000)
	for _, tc := range []struct {
		s    string
		want float64
		ok   bool
	}{
		{"1" + zeros + "e-100000", 1, true},
		{"-0." + zeros + "1e100001", -1, true},
		{"-0." + zeros, math.Copysign(0, -1), true},
		{"1." + zeros + "1", 0, false},
		{"1e" + zeros + "999", 0, false},
		{"5" + zeros + "e-100324", math.SmallestNonzeroFloat64, true},
	} {
		got, ok := typedJSONFloat(tc.s)
		if ok != tc.ok || ok && math.Float64bits(got) != math.Float64bits(tc.want) {
			t.Errorf("%d bytes: got %v/%v want %v/%v", len(tc.s), got, ok, tc.want, tc.ok)
		}
	}
}

func TestTypedJSONREPLContracts(t *testing.T) {
	var out bytes.Buffer
	r, err := NewREPL(t.TempDir(), &out)
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{"import enc/json as wire", "wire.Decode(wire.Parse(\"42\"), Int)", "wire.Schema(List[Int?])"} {
		if err := r.Eval(line); err != nil {
			t.Fatalf("%s: %v", line, err)
		}
	}
	if !strings.Contains(out.String(), "42") || !strings.Contains(out.String(), "anyOf") {
		t.Fatal(out.String())
	}
	for _, line := range []string{
		"import collections/list", "record R { ids: List[Int] }",
		"let r = R { ids: [1] }", "wire.Schema(R?)",
		"fun Take(x: R) Int { return Len(x.ids) }",
		"list.Append(r.ids, \"bad\")",
	} {
		if incomplete, err := r.SubmitInteractive(line, "", nil); incomplete || err != nil {
			t.Fatalf("%s: incomplete=%v err=%v", line, incomplete, err)
		}
	}
	_, err = r.SubmitInteractive("Take(r)", "", nil)
	var d *token.Diagnostic
	if !errors.As(err, &d) || d.Code != token.ContractMismatch {
		t.Fatalf("missing deep contract check: %v", err)
	}
}

func TestTypedJSONRecordConstructionNestedAlias(t *testing.T) {
	const program = `pkg main
import collections/list
record Inner { ids: List[Int] }
record Outer { count: Int, inner: Inner }
fun Change(xs: List) Int { list.Append(xs, "bad"); return 1 }
fun Good(xs: List) Int { list.Append(xs, 2); return 1 }
fun Main() {
    let xs = [1]
    let inner = Inner { ids: xs }
    let r = Outer { inner: inner, count: CALL(xs) }
    Println(r.inner.ids)
}`
	for _, tc := range []struct {
		call string
		bad  bool
	}{
		{"Change", true},
		{"Good", false},
	} {
		out, err := runTypedJSONGuest(t, strings.Replace(program, "CALL", tc.call, 1))
		var d *token.Diagnostic
		if tc.bad {
			if !errors.As(err, &d) || d.Code != token.ContractMismatch {
				t.Fatalf("nested alias: expected field contract diagnostic, got %v", err)
			}
		} else if err != nil || out != "[1, 2]\n" {
			t.Fatalf("valid mutation: %q %v", out, err)
		}
	}
}

func TestTypedJSONREPLDeclarationRollback(t *testing.T) {
	var out bytes.Buffer
	r, err := NewREPL(t.TempDir(), &out)
	if err != nil {
		t.Fatal(err)
	}
	submit := func(line string) error {
		t.Helper()
		incomplete, err := r.SubmitInteractive(line, "", nil)
		if incomplete {
			t.Fatalf("incomplete submission: %s", line)
		}
		return err
	}
	if err := submit("record R { children: List[R] }"); err == nil {
		t.Fatal("recursive typed record accepted")
	}
	for _, line := range []string{
		"record R { ids: List[Int] }",
		"import enc/json",
		"fun DecodeR(s: String) R { return json.Decode(json.Parse(s), R) }",
		"let r = DecodeR(\"{\\\"ids\\\":[1]}\")",
		"json.Schema(Dict[String,List[R?]])",
		"Println(r.ids)",
	} {
		if err := submit(line); err != nil {
			t.Fatalf("%s: %v", line, err)
		}
	}
	if !strings.Contains(out.String(), "[1]") || !strings.Contains(out.String(), "anyOf") {
		t.Fatal(out.String())
	}
}

func TestTypedJSONLongFloatDocumentBoundary(t *testing.T) {
	zeros := strings.Repeat("0", 100000)
	for _, tc := range []struct {
		raw  string
		want float64
	}{
		{"1" + zeros + "e-100000", 1},
		{"17976931348623157" + zeros + "e-99708", math.MaxFloat64},
		{"-0." + zeros, math.Copysign(0, -1)},
	} {
		m := &machine{}
		at := token.Pos{}
		doc := parseDocument(m, at, tc.raw)
		r := decodeDocumentCall(true)(m, at, []any{doc, &typedJSONShape{kind: "Float"}}).(inputResult)
		if r.failure != nil || math.Float64bits(r.value.(float64)) != math.Float64bits(tc.want) {
			t.Fatalf("long document number: failed to decode %d bytes to %g: %+v", len(tc.raw), tc.want, r)
		}
	}
}
