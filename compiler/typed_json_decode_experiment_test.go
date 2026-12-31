//go:build nutria_experimental_typed_json

package compiler

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/big"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/nutria-lang/nutriac/token"
)

const typedFindingSource = `pkg main
import (enc/json as wire, core/result, collections/list)
enum Severity { Low, Medium, High }
record Finding {
    title: String,
    line: Int,
    severity: Severity,
    confidence: Float?,
    tags: List[String],
    counts: Dict[String, Int]
}
record Report {
    findings: List[Finding],
    note: String?
}
fun Accept(r: Report) Int { return Len(r.findings) }
fun AcceptTags(xs: List[String]) Int { return Len(xs) }
fun Produce(xs: List[String]) List[String] { return xs }
`
const goodFinding = `{"title":"x","line":9007199254740993.0,"severity":"High","confidence":0.1,"tags":["a","b"],"counts":{"n":1e0}}`
const goodReport = `{"findings":[` + goodFinding + `],"note":null}`

func runTypedJSONGuest(t *testing.T, src string) (string, error) {
	t.Helper()
	path := source(t, t.TempDir(), "main.nutria", src)
	if ds := Check(path, nil).Diagnostics; len(ds) != 0 {
		return "", ds[0]
	}
	var out bytes.Buffer
	err := RunWithOptions(path, &out, RunOptions{})
	return out.String(), err
}

func TestTypedJSONDecodeGuest(t *testing.T) {
	body := fmt.Sprintf(`
fun Main() {
    let d = wire.Parse(%q)
    let r = wire.Decode(d, Report)
    Println(r.findings[0].line)
    Println(r.findings[0].severity)
    Println(r.findings[0].confidence)
    Println(r.note)
    Println(Accept(r))
    Println(AcceptTags(r.findings[0].tags))
    Println(Produce(r.findings[0].tags))
    Println(wire.Decode(wire.Parse("[1,2.0,3e0]"), List[Int]))
    Println(wire.Decode(wire.Parse("{\"a\":10.0}"), Dict[String,Int])["a"])
    Println(wire.Decode(wire.Parse("null"), String?))
    let x = wire.TryDecode(d, Report)
    Println(result.Ok(x))
    Println(result.Details(x))
}
`, goodReport)
	got, err := runTypedJSONGuest(t, typedFindingSource+body)
	want := "9007199254740993\nSeverity.High\n0.1\nnull\n1\n2\n[a, b]\n[1, 2, 3]\n10\nnull\ntrue\nnull\n"
	if err != nil || got != want {
		t.Fatalf("got %q err=%v want %q", got, err, want)
	}
}

func TestTypedJSONDecodeNumbers(t *testing.T) {
	for _, tc := range []struct {
		s  string
		v  int64
		ok bool
	}{
		{"0", 0, true}, {"-0e100000", 0, true}, {"1.0", 1, true}, {"1e+0", 1, true}, {"100e-2", 1, true}, {"1.2e1", 12, true}, {"-1.20e1", -12, true},
		{"9007199254740993.0", 9007199254740993, true}, {"9223372036854775807.00", math.MaxInt64, true}, {"-9223372036854775808", math.MinInt64, true}, {"-9223372036854775808.0", math.MinInt64, true},
		{"9223372036854775808", 0, false}, {"-9223372036854775809", 0, false}, {"1e10000", 0, false}, {"1e-10000", 0, false}, {"1.001", 0, false}, {"1e-1", 0, false},
	} {
		got, ok := typedJSONInt(tc.s)
		if ok != tc.ok || ok && got != tc.v {
			t.Errorf("%s got %d/%t want %d/%t", tc.s, got, ok, tc.v, tc.ok)
		}
	}
	for _, tc := range []struct {
		s  string
		ok bool
	}{
		{"0.1", true}, {"1.10", true}, {"1e-10", true}, {"1.2345678901234567", true}, {"9007199254740992", true}, {"9007199254740993", false},
		{"0.10000000000000001", false}, {"1e309", false}, {"1e-999", false}, {"5e-324", true}, {"4e-324", false}, {"-0", true}, {"-0.0", true}, {"0e999999999999999999", true},
	} {
		got, ok := typedJSONFloat(tc.s)
		if ok != tc.ok {
			t.Errorf("%s got %v/%t want %t", tc.s, got, ok, tc.ok)
		}
	}
}

func TestTypedJSONDecodeAggregates(t *testing.T) {
	src := typedFindingSource + `fun Main() {}
`
	path := source(t, t.TempDir(), "main.nutria", src)
	m := &machine{}
	pkg, at := m.preparePackage(path, &bytes.Buffer{}, false)
	target, err := shapeFromText(pkg, nil, "Finding")
	if err != nil {
		t.Fatal(err)
	}
	raw := `{"title":12,"line":1.5,"severity":"low","confidence":"bad","tags":[3,false],"counts":{"a":1.2},"extra":true}`
	doc := parseDocument(m, at, raw)
	r := decodeDocumentCall(true)(m, at, []any{doc, target}).(inputResult)
	if r.value != nil || r.failure == nil || r.failure.code != "invalid_shape" {
		t.Fatalf("result %+v", r)
	}
	all := append([]documentDiagnostic{*r.failure.details}, r.failure.moreDetails...)
	var paths []string
	for _, d := range all {
		paths = append(paths, d.path)
		if d.start < 0 || d.end < d.start || d.end > len(raw) {
			t.Fatalf("span %+v", d)
		}
	}
	want := []string{"/title", "/line", "/severity", "/confidence", "/tags/0", "/tags/1", "/counts/a", "/extra"}
	if !reflect.DeepEqual(paths, want) {
		t.Fatalf("got %v want %v", paths, want)
	}
	if r.failure.detailsTruncated {
		t.Fatal("unexpected truncation")
	}
	if all[1].code != "number_not_representable" || raw[all[1].start:all[1].end] != "1.5" {
		t.Fatalf("number span %+v", all[1])
	}
	details := resultModule().native["Details"]
	dict := details(m, at, []any{r}).(*ordered)
	entries := dict.items["errors"].(*list)
	if entries.length() != len(want) {
		t.Fatal("lost errors")
	}
	entries.item(0).(*ordered).put("code", "changed")
	if details(m, at, []any{r}).(*ordered).items["errors"].(*list).item(0).(*ordered).items["code"] == "changed" {
		t.Fatal("mutable error alias")
	}
	missing := decodeDocumentCall(true)(m, at, []any{parseDocument(m, at, `{}`), target}).(inputResult)
	if missing.failure.details.code != "missing_field" || missing.failure.details.path != "/title" || missing.failure.details.start != 1 || missing.failure.details.end != 1 {
		t.Fatalf("missing: %+v", missing.failure.details)
	}
	listTarget, _ := shapeFromText(pkg, nil, "List[Int]")
	raw = "[" + strings.Repeat("false,", 20) + "false]"
	r = decodeDocumentCall(true)(m, at, []any{parseDocument(m, at, raw), listTarget}).(inputResult)
	if len(r.failure.moreDetails) != maxTypedJSONErrors-1 || !r.failure.detailsTruncated {
		t.Fatalf("expected bounded/truncated errors %+v", r.failure)
	}
	_, failure := captureJSON91(func() any { return decodeDocumentCall(false)(m, at, []any{parseDocument(m, at, `{}`), target}) })
	if d, ok := failure.(*token.Diagnostic); !ok || d.Code != token.InvalidJSONShape || len(d.Details) != 6 {
		t.Fatalf("strict error %v", failure)
	}
}

func TestTypedJSONSchema(t *testing.T) {
	src := typedFindingSource + `fun Main() {
    Println(wire.Dumps(wire.Schema(Report)))
    Println(wire.Dumps(wire.Schema(List[Int])))
}
`
	got, err := runTypedJSONGuest(t, src)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(got), "\n")
	if len(lines) != 2 {
		t.Fatal(got)
	}
	var s map[string]any
	if err := json.Unmarshal([]byte(lines[0]), &s); err != nil {
		t.Fatal(err)
	}
	if s["$schema"] != typedJSONSchemaVersion || s["type"] != "object" || s["additionalProperties"] != false {
		t.Fatal(s)
	}
	props := s["properties"].(map[string]any)
	findings := props["findings"].(map[string]any)
	item := findings["items"].(map[string]any)
	if findings["type"] != "array" || item["additionalProperties"] != false {
		t.Fatal(item)
	}
	f := item["properties"].(map[string]any)
	if !reflect.DeepEqual(f["severity"].(map[string]any)["enum"], []any{"Low", "Medium", "High"}) || f["counts"].(map[string]any)["additionalProperties"].(map[string]any)["type"] != "integer" {
		t.Fatal(f)
	}
	if len(props["note"].(map[string]any)["anyOf"].([]any)) != 2 {
		t.Fatal(props)
	}
	if !reflect.DeepEqual(item["required"], []any{"title", "line", "severity", "confidence", "tags", "counts"}) {
		t.Fatal(item)
	}
	// The exact integer endpoints are represented as Int in the guest schema.
	if !strings.Contains(lines[1], `"minimum":-9223372036854775808`) || !strings.Contains(lines[1], `"maximum":9223372036854775807`) {
		t.Fatal(lines[1])
	}
	for _, body := range []string{`let _ = wire.Schema(Report, "closed_record")`, `let _ = wire.Schema(Int, "closed_record")`, `let _ = wire.Schema(Report, "unknown-profile")`} {
		_, err := runTypedJSONGuest(t, typedFindingSource+"fun Main(){ "+body+" }")
		var d *token.Diagnostic
		if !errors.As(err, &d) || d.Code != token.InvalidJSONTarget {
			t.Fatalf("%s: %v", body, err)
		}
	}
	_, err = runTypedJSONGuest(t, `pkg main
import enc/json
record R { name: String, tags: List[String], note: String? }
fun Main() { let _ = json.Schema(R, "closed_record") }
`)
	if err != nil {
		t.Fatal(err)
	}
}
func TestTypedJSONDeepBoundaryMutation(t *testing.T) {
	for _, tc := range []string{
		"list.Append(r.findings[0].tags, 10); Println(Accept(r))",
		"list.Append(r.findings[0].tags, 10); let _ = Report { ...r, note: null }",
		"list.Append(r.findings[0].tags, 10); let _ = Produce(r.findings[0].tags)",
		"let _ = Finding { title:\"x\", line:1, severity:Severity.Low, confidence:null, tags:[1], counts:{} }",
	} {
		body := fmt.Sprintf("fun Main() { let r = wire.Decode(wire.Parse(%q), Report); %s }", goodReport, tc)
		_, err := runTypedJSONGuest(t, typedFindingSource+body)
		var d *token.Diagnostic
		if !errors.As(err, &d) || d.Code != token.ContractMismatch {
			t.Errorf("%s: %v", tc, err)
		}
	}
	// A typed return must re-evaluate the deep contract after mutation.
	_, err := runTypedJSONGuest(t, `pkg main
import collections/list
fun F(xs: List[String]) List[String] {
    list.Append(xs, 1)
    return xs
}
fun Main(){ let _ = F(["x"]) }
`)
	var d *token.Diagnostic
	if !errors.As(err, &d) || d.Code != token.ReturnContractMismatch {
		t.Fatalf("typed return: %v", err)
	}
}
func TestTypedJSONStaticTargets(t *testing.T) {
	for _, body := range []string{
		`let doc = wire.Parse("1"); let t = "Int"; let _ = wire.Decode(doc,t)`,
		`let doc = wire.Parse("1"); let _ = wire.Decode(doc,List)`,
		`let doc = wire.Parse("1"); let _ = wire.Decode(doc,Dict[Int,String])`,
		`let decode = wire.Decode`,
		`let _ = wire.Decode("1",Int)`,
		`let wrong = "{}"; let _ = wire.Decode(wrong,Report)`,
	} {
		p := source(t, t.TempDir(), "main.nutria", typedFindingSource+"fun Main(){"+body+"}")
		if ds := Check(p, nil).Diagnostics; len(ds) == 0 {
			t.Errorf("checker accepted %s", body)
		}
	}
	for _, src := range []string{
		`pkg main
import enc/json
record R { thing }
fun Main(){let _ = json.Schema(R)}`,
		`pkg main
import enc/json
record R { children: List[R] }
fun Main(){let _ = json.Schema(R)}`,
		`pkg main
import enc/json
record R { items: List }
fun Main(){let _ = json.Schema(R)}`,
	} {
		p := source(t, t.TempDir(), "main.nutria", src)
		if ds := Check(p, nil).Diagnostics; len(ds) == 0 {
			t.Errorf("checker accepted %s", src)
		}
	}
}

func TestTypedJSONImportedTarget(t *testing.T) {
	root := t.TempDir()
	source(t, root, "models/model.nutria", `pkg models
enum Status { Ready, Done }
record Item { name: String, status: Status, values: List[Int?] }
record Box { items: List[Item] }
`)
	entry := source(t, root, "main.nutria", `pkg main
import (enc/json as wire, models as m)
record Wrapper { item: m.Item? }
fun Main() {
    let x = wire.Decode(wire.Parse("{\"items\":[{\"name\":\"ok\",\"status\":\"Ready\",\"values\":[1,null]}]}"), m.Box)
    Println(x.items[0].status)
    Println(x.items[0].values)
    Println(wire.Encode(x, m.Box))
    let y = wire.Decode(wire.Parse("{\"item\":null}"), Wrapper)
    Println(y.item)
}
`)
	if ds := Check(entry, nil).Diagnostics; len(ds) != 0 {
		t.Fatal(ds)
	}
	var out bytes.Buffer
	if err := RunWithOptions(entry, &out, RunOptions{}); err != nil || out.String() != "Status.Ready\n[1, null]\n{\"items\":[{\"name\":\"ok\",\"status\":\"Ready\",\"values\":[1,null]}]}\nnull\n" {
		t.Fatalf("%q %v", out.String(), err)
	}
}

func TestTypedJSONSchemaDetached(t *testing.T) {
	pkg := &module{name: "main"}
	target, err := shapeFromText(pkg, nil, "List[Int?]")
	if err != nil {
		t.Fatal(err)
	}
	first := schemaDocumentCall(&machine{}, token.Pos{}, []any{target}).(*ordered)
	first.put("type", "changed")
	first.items["items"].(*ordered).items["anyOf"].(*list).item(0).(*ordered).put("type", "changed")
	second := schemaDocumentCall(&machine{}, token.Pos{}, []any{target}).(*ordered)
	if second.items["type"] != "array" || second.items["items"].(*ordered).items["anyOf"].(*list).item(0).(*ordered).items["type"] != "integer" {
		t.Fatal("schema shares mutable output")
	}
}

func TestTypedJSONDecodeBudget(t *testing.T) {
	pkg := &module{name: "main"}
	target, _ := shapeFromText(pkg, nil, "List[Int]")
	doc := parseDocument(&machine{}, token.Pos{}, `[1,2,3,4]`)
	m := &machine{}
	want := decodeDocumentCall(true)(m, token.Pos{}, []any{doc, target}).(inputResult)
	cost := m.steps
	if want.failure != nil || cost == 0 {
		t.Fatalf("unexpected %v cost=%d", want, cost)
	}
	m = &machine{stepBudgetDelta: cost - DefaultRunSteps}
	if r := decodeDocumentCall(true)(m, token.Pos{}, []any{doc, target}).(inputResult); r.failure != nil || m.steps != cost {
		t.Fatalf("exact budget got %+v %d", r, m.steps)
	}
	_, failure := captureJSON91(func() any {
		return decodeDocumentCall(true)(&machine{stepBudgetDelta: cost - 1 - DefaultRunSteps}, token.Pos{}, []any{doc, target})
	})
	if d, ok := failure.(*token.Diagnostic); !ok || d.Code != token.StepLimit {
		t.Fatalf("TryDecode swallowed limit: %v", failure)
	}
}

// Independent rational-number oracle, bounded to modest exponents so the
// oracle itself never constructs huge integers. Production has its own
// huge-exponent boundary tests and does not use unbounded big arithmetic.
func FuzzTypedJSONNumberPrecision(f *testing.F) {
	for _, s := range []string{"0", "-0", "0.1", "1e0", "12e-1", "9223372036854775807.0", "9007199254740993", "5e-324", "0e100", "1.2345678901234567"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		if len(s) == 0 || len(s) > 100 || !json.Valid([]byte(s)) || s[0] != '-' && (s[0] < '0' || s[0] > '9') || strings.ContainsAny(s, " \n\r\t") {
			t.Skip()
		}
		if i := strings.IndexAny(s, "eE"); i >= 0 {
			e, err := strconv.Atoi(s[i+1:])
			if err != nil || e > 350 || e < -350 {
				t.Skip()
			}
		}
		want, ok := new(big.Rat).SetString(s)
		if !ok {
			t.Skip()
		}
		i, valid := typedJSONInt(s)
		intOK := want.IsInt() && want.Num().IsInt64()
		if valid != intOK || valid && i != want.Num().Int64() {
			t.Fatalf("%q Int %d/%t want %v", s, i, valid, want)
		}
		x, fOK := typedJSONFloat(s)
		parsed, err := strconv.ParseFloat(s, 64)
		wantOK := false
		if err == nil && !math.IsInf(parsed, 0) && !math.IsNaN(parsed) {
			back, ok := new(big.Rat).SetString(strconv.FormatFloat(parsed, 'g', -1, 64))
			wantOK = ok && want.Cmp(back) == 0
		}
		if fOK != wantOK || fOK && math.Float64bits(x) != math.Float64bits(parsed) {
			t.Fatalf("%q Float %v/%t want %v/%t", s, x, fOK, parsed, wantOK)
		}
	})
}

func FuzzTypedJSONDecodeBoundary(f *testing.F) {
	for _, s := range []string{`[{"x":0.1,"y":null}]`, `[{"x":1e999}]`, `[{"x":"bad"}]`, `[]`, `null`, `{"x":1}`, `[{},{"a":1}]`} {
		f.Add(s)
	}
	target, _ := shapeFromText(&module{name: "main"}, nil, "List[Dict[String,Float?]]")
	f.Fuzz(func(t *testing.T, s string) {
		if len(s) > 8192 {
			t.Skip()
		}
		raw, p := captureJSON91(func() any { return documentTry(&machine{}, s) })
		if p != nil {
			if d, ok := p.(*token.Diagnostic); ok && d.Code == token.JSONDocumentLimit {
				return
			}
			t.Fatalf("parse panic: %v", p)
		}
		parsed := raw.(inputResult)
		if parsed.failure != nil {
			return
		}
		m := &machine{}
		r := decodeDocumentCall(true)(m, token.Pos{}, []any{parsed.value, target}).(inputResult)
		if r.failure != nil {
			if r.value != nil || r.failure.details == nil || len(r.failure.moreDetails) >= maxTypedJSONErrors {
				t.Fatal("invalid aggregate failure")
			}
			return
		}
		if !typedJSONMatches(&machine{}, token.Pos{}, target, r.value, 0) {
			t.Fatal("decoder exposed invalid typed value")
		}
	})
}

func TestTypedJSONVMBoundary(t *testing.T) {
	if !ExperimentalVMAvailable {
		t.Skip("VM not linked")
	}
	src := typedFindingSource + fmt.Sprintf(`fun Main() {
	    let r = wire.Decode(wire.Parse(%q), Report)
	    let tags = Produce(r.findings[0].tags)
	    Println(tags)
	    Println(wire.Dumps(wire.Schema(Report)))
	}`, goodReport)
	path := source(t, t.TempDir(), "main.nutria", src)
	var ref string
	for _, vm := range []bool{false, true} {
		var out bytes.Buffer
		if err := RunWithOptions(path, &out, RunOptions{ExperimentalBytecode: vm}); err != nil {
			t.Fatalf("vm=%t: %v", vm, err)
		}
		if !vm {
			ref = out.String()
		} else if out.String() != ref {
			t.Fatalf("VM output parity: %q != %q", out.String(), ref)
		}
	}
}
