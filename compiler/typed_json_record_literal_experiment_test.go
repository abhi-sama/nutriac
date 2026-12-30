//go:build nutria_experimental_typed_json

package compiler

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/nutria-lang/nutriac/token"
)

func TestTypedJSONRecordLiteralNestedPreflight(t *testing.T) {
	const preamble = `pkg main
import (enc/json, core/result)
record R { ids: List[Int] }
record D { rows: List[Dict[String,List[Int?]]] }
record N { ids: List[Int]? }
fun Maybe() Int? { return null }
`
	for _, tc := range []struct {
		body    string
		bad     bool
		message string
	}{
		{`let _ = R { ids: [1, "bad"] }`, true, "R.ids expects Int, got String"},
		{`Println(json.Encode(R{ids: [1, "bad"]}, R))`, true, "R.ids expects Int, got String"},
		{`let _ = json.TryEncode(R{ids:[1,"bad"]}, R)`, true, "R.ids expects Int, got String"},
		{`let r = R { ids: [1] }; let _ = R { ...r, ids: ["bad"] }`, true, "R.ids expects Int, got String"},
		{`let _ = D { rows: [{"x": [1, null, "bad"]}] }`, true, "D.rows expects Int?, got String"},
		{`let _ = D { rows: [{1: [1]}] }`, true, "D.rows expects String, got Int"},
		{`let _ = N { ids: [null] }`, true, "N.ids expects Int, got null"},
		{`let _ = R { ids: [1, 2] }`, false, ""},
		{`let _ = D { rows: [{"x":[1,null]}] }`, false, ""},
		{`let _ = N { ids: null }`, false, ""},
		{`let _ = N { ids: [1] }`, false, ""},
		{`let x = [1,"bad"]; let _ = R{ids:x}`, false, ""}, // mutable contents are not a proof
		{`let _ = R { ids: [Maybe()] }`, false, ""},        // nullable function result remains unknown
	} {
		p := source(t, t.TempDir(), "main.nutria", preamble+"fun Main(){ "+tc.body+" }")
		ds := Check(p, nil).Diagnostics
		if tc.bad {
			if len(ds) != 1 || ds[0].Code != token.ContractMismatch || !strings.Contains(ds[0].Message, tc.message) {
				t.Fatalf("%s: %v", tc.body, ds)
			}
			if !ds[0].Range.Valid() || ds[0].Range[3] <= ds[0].Range[1] {
				t.Fatalf("missing offending element span: %+v", ds[0])
			}
			// All witnesses are ASCII. Assert the range identifies the
			// individual offending literal, not the whole collection.
			witness := `"bad"`
			if strings.Contains(tc.message, "got null") {
				witness = "null"
			}
			if strings.Contains(tc.message, "got Int") {
				witness = "1"
			}
			line := ds[0].SourceLine
			if int(ds[0].Range[3])-1 > len(line) || line[ds[0].Range[1]-1:ds[0].Range[3]-1] != witness {
				t.Fatalf("wanted offending literal %q, got %+v", witness, ds[0])
			}

		} else if len(ds) != 0 {
			t.Fatalf("%s: %v", tc.body, ds)
		}
	}
}

func TestTypedJSONRecordNestedLiteralDynamicBoundary(t *testing.T) {
	p := source(t, t.TempDir(), "main.nutria", `pkg main
record R { ids: List[Int] }
fun Main() { let ids=[1,"bad"]; let _ = R{ids:ids} }`)
	if ds := Check(p, nil).Diagnostics; len(ds) != 0 {
		t.Fatal(ds)
	}
	var out bytes.Buffer
	var d *token.Diagnostic
	if err := RunWithOptions(p, &out, RunOptions{}); !errors.As(err, &d) || d.Code != token.ContractMismatch || out.Len() != 0 {
		t.Fatalf("%q %v", out.String(), err)
	}
}

func TestTypedJSONImportedRecordNestedPreflight(t *testing.T) {
	root := t.TempDir()
	source(t, root, "models/model.nutria", `pkg models
record R { ids: List[Int] }`)
	p := source(t, root, "main.nutria", `pkg main
import models as m
fun Main(){let _ = m.R { ids: [1,"bad"] }}`)
	ds := Check(p, nil).Diagnostics
	if len(ds) != 1 || ds[0].Code != token.ContractMismatch || !strings.Contains(ds[0].Message, "R.ids expects Int, got String") {
		t.Fatal(ds)
	}
}
