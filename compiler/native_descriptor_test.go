package compiler

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"reflect"
	"testing"
	"testing/fstest"

	"github.com/nutria-lang/nutriac/token"
)

type pilotShape struct {
	Kind    string
	Element *pilotShape
	Success *pilotShape
	Reason  string
}
type pilotContract struct {
	Returns  []pilotShape
	Failures struct {
		Recoverable []string `json:"recoverable_codes"`
		Complete    bool     `json:"recoverable_complete"`
		FatalCodes  []string `json:"fatal_codes"`
	}
	Capabilities struct {
		Requirements []struct {
			Category string
			Index    *int `json:"argument_index"`
			Resource string
		}
		Complete bool
	}
	Availability struct {
		Installed      *bool
		Platforms      []string
		BuildCondition string `json:"build_condition"`
	}
}

func pilotExport(t *testing.T, name string) (*ExportDoc, pilotContract) {
	t.Helper()
	doc, err := Document(name)
	if err != nil || len(doc.Packages) != 1 || len(doc.Packages[0].Exports) != 1 {
		t.Fatalf("%s: %v", name, err)
	}
	e := doc.Packages[0].Exports[0]
	var c pilotContract
	if err := json.Unmarshal(e.Contract, &c); err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	if c.Availability.Installed == nil || !*c.Availability.Installed || !reflect.DeepEqual(c.Availability.Platforms, []string{"native", "js/wasm", "wasip1/wasm"}) {
		t.Fatalf("%s: invalid availability %+v", name, c.Availability)
	}
	return e, c
}
func TestNativeDescriptorPilot(t *testing.T) {
	e, c := pilotExport(t, "math.Min")
	if len(c.Returns) != 2 || c.Returns[0].Kind != "Int" || c.Returns[1].Kind != "Float" || !reflect.DeepEqual(e.Arguments.Alternatives, [][][]string{{{"Int"}, {"Int"}}, {{"Float"}, {"Float"}}}) {
		t.Fatalf("wrong alternatives: %+v %+v", c.Returns, e.Arguments)
	}
	e, c = pilotExport(t, "text.ByteLen")
	if len(c.Returns) != 1 || c.Returns[0].Kind != "Int" || !c.Failures.Complete ||
		len(c.Failures.Recoverable) != 0 || len(c.Failures.FatalCodes) != 0 ||
		!c.Capabilities.Complete || len(c.Capabilities.Requirements) != 0 || e.Grant != "" {
		t.Fatalf("ByteLen descriptor: %+v", c)
	}
	_, c = pilotExport(t, "text.Split")
	if c.Returns[0].Kind != "List" || c.Returns[0].Element.Kind != "String" || !reflect.DeepEqual(c.Failures.FatalCodes, []string{token.InvalidSplit}) {
		t.Fatal(c)
	}
	e, c = pilotExport(t, "io/text.TryLoad")
	if c.Returns[0].Kind != "Result" || c.Returns[0].Success.Kind != "String" || !c.Failures.Complete || !reflect.DeepEqual(c.Failures.Recoverable, []string{"not_found", "io_error", "invalid_utf8"}) || len(c.Capabilities.Requirements) != 1 || !c.Capabilities.Complete {
		t.Fatal(c)
	}
	r := c.Capabilities.Requirements[0]
	if r.Category != "fs.read" || r.Index == nil || *r.Index != 0 || e.Grant != "--allow-read=PATH" {
		t.Fatal(r)
	}
	// Bytes exposed to Go callers are independently owned.
	e.Contract[0] = 'x'
	_, _ = pilotExport(t, "text.TryLoad")
	e, c = pilotExport(t, "text.TryCreate")
	if len(c.Returns) != 1 || c.Returns[0].Kind != "Result" || c.Returns[0].Success.Kind != "Bool" || !c.Failures.Complete || !reflect.DeepEqual(c.Failures.Recoverable, []string{"already_exists", "not_found", "io_error"}) || !c.Capabilities.Complete || len(c.Capabilities.Requirements) != 1 || c.Capabilities.Requirements[0].Category != "fs.create" || e.Grant != "--allow-create=PATH" {
		t.Fatal(c)
	}
	e.Contract[0] = 'x'
	_, _ = pilotExport(t, "text.TryCreate")
	if parallelExperimentEnabled {
		_, c = pilotExport(t, "list.Map")
		if c.Returns[0].Kind != "List" || c.Returns[0].Element.Kind != "unknown" || c.Returns[0].Element.Reason == "" || c.Capabilities.Complete || c.Availability.BuildCondition != "!nutria_experimental_typed_loop || nutria_experimental_parallel" {
			t.Fatal(c)
		}
	} else {
		if _, d := Document("list.Map"); d == nil {
			t.Fatal("unavailable Map exposed")
		}
		doc, d := Document("collections/list")
		if d != nil {
			t.Fatal(d)
		}
		for _, e := range doc.Packages[0].Exports {
			if e.Name == "Map" || e.Name == "Filter" || e.Name == "ParallelMap" || e.Name == "ParallelFilter" {
				t.Fatalf("unavailable transform %s in installed catalog", e.Name)
			}
		}
	}
	if jpDocs != "" {
		_, c = pilotExport(t, "json.TryQuery")
		if c.Returns[0].Kind != "Result" || c.Returns[0].Success.Kind != "List" || c.Returns[0].Success.Element.Kind != "unknown" || !reflect.DeepEqual(c.Failures.Recoverable, []string{"invalid_jsonpath", "invalid_json_value"}) || c.Availability.BuildCondition != "nutria_experimental_jsonpath" {
			t.Fatal(c)
		}
	} else if _, d := Document("json.TryQuery"); d == nil {
		t.Fatal("unavailable JSONPath exposed")
	}
	doc, err := Document("Len")
	if err != nil || doc.Packages[0].Exports[0].Contract != nil {
		t.Fatal("non-pilot metadata must remain absent")
	}
}

type deniedDescriptorFS struct{}

func (deniedDescriptorFS) Open(string) (fs.File, error) { return nil, fs.ErrPermission }

func TestNativeDescriptorRuntimeParity(t *testing.T) {
	source := `pkg main
import io/text
import math
fun I() Int { return math.Min(2,1) }
fun F() Float { return math.Min(2.5,1.5) }
fun S(x: String) String { return x }
fun Main() {
    Println(I(), F(), S(text.Split("a,b",",")[1]))
    for p := ["valid.txt","missing.txt","invalid.txt"] {
        match text.TryLoad(p) {
            ok(value) { Println(S(value)) }
            err(code, _) { Println(code) }
        }
    }
}
`
	files := fstest.MapFS{"valid.txt": {Data: []byte("valid")}, "invalid.txt": {Data: []byte{0xff}}}
	var out bytes.Buffer
	if err := RunEmbedded(context.Background(), EmbeddedOptions{Source: source, Stdout: &out, ReadFS: files}); err != nil || out.String() != "1 1.5 b\nvalid\nnot_found\ninvalid_utf8\n" {
		t.Fatalf("%q %v", out.String(), err)
	}
	out.Reset()
	// An installed adapter denying a file returns an operational io_error;
	// the absence of an adapter is instead a fatal capability denial.
	read := `pkg main
import io/text
fun Main() { match text.TryLoad("x.txt") { ok(_) { Println("unexpected") } err(code, _) { Println(code) } } }
`
	if err := RunEmbedded(context.Background(), EmbeddedOptions{Source: read, Stdout: &out, ReadFS: deniedDescriptorFS{}}); err != nil || out.String() != "io_error\n" {
		t.Fatalf("permission: %q %v", out.String(), err)
	}
	_, _ = pilotExport(t, "text.TryLoad")
	var d *token.Diagnostic
	err := RunEmbedded(context.Background(), EmbeddedOptions{Source: source, Stdout: io.Discard})
	if !errors.As(err, &d) || d.Code != token.EmbeddedDenied {
		t.Fatalf("missing grant: %v", err)
	}
	for _, tc := range []struct{ body, code string }{
		{`let _ = math.Min(1,2.0)`, token.NumericConversion},
		{`let _ = text.Split("a","")`, token.InvalidSplit},
	} {
		err := RunEmbedded(context.Background(), EmbeddedOptions{Source: "pkg main\nimport io/text\nimport math\nfun Main() { " + tc.body + " }\n"})
		if !errors.As(err, &d) || d.Code != tc.code {
			t.Fatalf("%s: %v", tc.body, err)
		}
	}
	if parallelExperimentEnabled {
		out.Reset()
		src := `pkg main
import collections/list
fun Main() { let xs = list.Map([1,2], fun(x) { if x == 1 { return 1 }
    return "b" }); Println(xs[0],xs[1]) }
`
		if err := RunEmbedded(context.Background(), EmbeddedOptions{Source: src, Stdout: &out}); err != nil {
			t.Fatal(err)
		}
		// The heterogeneous result exercises the explicit unknown element shape.
		if out.String() != "1 b\n" {
			t.Fatalf("Map output: %q", out.String())
		}
	}
	if jpDocs != "" {
		out.Reset()
		src := `pkg main
import enc/json
fun Main() {
    let r = json.TryQuery({"a": 1}, "$.a")
    match r { ok(v) { Println(v[0]) } err(code, _) { Println(code) } }
    match json.TryQuery({}, "$[") { ok(_) { Println("bad") } err(code, _) { Println(code) } }
    match json.TryQuery({}, 42) { ok(_) { Println("bad") } err(code, _) { Println(code) } }
}
`
		if err := RunEmbedded(context.Background(), EmbeddedOptions{Source: src, Stdout: &out}); err != nil || out.String() != "1\ninvalid_jsonpath\ninvalid_jsonpath\n" {
			t.Fatalf("%q: %v", out.String(), err)
		}
	}
}
