//go:build nutria_experimental_typed_json

package compiler

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"unsafe"

	"github.com/nutria-lang/nutriac/token"
)

func documentTry(m *machine, s string) inputResult {
	return parseDocumentCall(true)(m, token.Pos{}, []any{s}).(inputResult)
}

func TestTypedJSONDocumentIndex(t *testing.T) {
	raw := ` {"a":[1.0,1e+0,-0,9007199254740993,1e10000, true,null,{"b":"\uD83D\uDE00"}],"z":""} `
	backing := strings.Repeat("x", 4096) + raw
	s := backing[4096:]
	doc := parseDocument(&machine{}, token.Pos{}, s)
	if unsafe.StringData(doc.source) == unsafe.StringData(s) || doc.source != raw {
		t.Fatal("source not detached")
	}
	if unsafe.Sizeof(documentToken{}) != 16 {
		t.Fatal("unexpected token size")
	}
	want := []struct {
		kind documentKind
		lex  string
		next uint32
	}{
		{documentObject, strings.TrimSpace(raw), 15},
		{documentKey, `"a"`, 2},
		{documentArray, `[1.0,1e+0,-0,9007199254740993,1e10000, true,null,{"b":"\uD83D\uDE00"}]`, 13},
		{documentNumber, "1.0", 4}, {documentNumber, "1e+0", 5}, {documentNumber, "-0", 6},
		{documentNumber, "9007199254740993", 7}, {documentNumber, "1e10000", 8},
		{documentBool, "true", 9}, {documentNull, "null", 10}, {documentObject, `{"b":"\uD83D\uDE00"}`, 13},
		{documentKey, `"b"`, 12}, {documentString, `"\uD83D\uDE00"`, 13},
		{documentKey, `"z"`, 14}, {documentString, `""`, 15},
	}
	if doc.tokens.count != len(want) {
		t.Fatalf("tokens=%v", doc.tokens)
	}
	for i := 0; i < doc.tokens.count; i++ {
		tok := doc.tokens.at(i)
		w := want[i]
		if tok.kind != w.kind || doc.source[tok.start:tok.end] != w.lex || tok.next != w.next {
			t.Fatalf("token %d: %+v %q want %+v", i, tok, doc.source[tok.start:tok.end], w)
		}
	}
	if doc.String() != "<JSON Document>" || typeName(doc) != "json.Document" {
		t.Fatal("opaque type display")
	}
}
func TestTypedJSONStrictGrammar(t *testing.T) {
	for _, s := range []string{`null`, `true`, `false`, `0`, `-0`, `1.23e-9999`, `1e+9999999999`, `"\u0000"`, `"\uFFFD"`, `"�"`, `"😀"`, `"\ud83d\ude00"`, `["\"","\\","\/","\b","\f","\n","\r","\t"]`, `{"A":1,"a":2,"é":3,"e\u0301":4}`, `{"x":{"a":1},"y":{"a":2}}`, " \r\t\n[]"} {
		if !json.Valid([]byte(s)) {
			t.Fatalf("bad valid fixture %q", s)
		}
		if r := documentTry(&machine{}, s); r.failure != nil {
			t.Errorf("%q: %+v", s, r.failure)
		}
	}
	for _, tc := range []struct{ s, code, path string }{
		{"", "invalid_syntax", ""}, {"01", "invalid_syntax", ""}, {"+1", "invalid_syntax", ""}, {"-", "invalid_syntax", ""}, {"1.", "invalid_syntax", ""}, {"1e", "invalid_syntax", ""}, {"1e+-2", "invalid_syntax", ""}, {"NaN", "invalid_syntax", ""}, {"Infinity", "invalid_syntax", ""}, {"true false", "invalid_syntax", ""}, {"nullx", "invalid_syntax", ""},
		{`[1,]`, "invalid_syntax", "/1"}, {`[1 2]`, "invalid_syntax", ""}, {`{"a":}`, "invalid_syntax", "/a"}, {`{"a" 1}`, "invalid_syntax", "/a"}, {`{"a":1,}`, "invalid_syntax", ""},
		{`{"a":1,"\u0061":2}`, "duplicate_key", "/a"}, {`{"😀":1,"\uD83D\uDE00":2}`, "duplicate_key", "/😀"}, {`{"a/b~":[{"x":1,"x":2}]}`, "duplicate_key", "/a~1b~0/0/x"},
		{`"\ud800"`, "invalid_surrogate", ""}, {`"\udc00"`, "invalid_surrogate", ""}, {`"\ud800\u0041"`, "invalid_surrogate", ""}, {`"\u123"`, "invalid_syntax", ""}, {`"\q"`, "invalid_syntax", ""},
		{"\"\x01\"", "invalid_syntax", ""}, {"\"\xff\"", "invalid_utf8", ""}, {"\ufeff{}", "invalid_syntax", ""},
	} {
		t.Run(tc.s, func(t *testing.T) {
			r := documentTry(&machine{}, tc.s)
			if r.value != nil || r.failure == nil || r.failure.code != "invalid_json" || r.failure.details == nil {
				t.Fatalf("wrong result %+v", r)
			}
			d := r.failure.details
			if d.code != tc.code || d.path != tc.path || d.start < 0 || d.end < d.start || d.end > len(tc.s) || d.pathTruncated {
				t.Fatalf("detail %+v", d)
			}
			_, f := captureJSON91(func() any { return parseDocumentCall(false)(&machine{}, token.Pos{}, []any{tc.s}) })
			diag, ok := f.(*token.Diagnostic)
			if !ok || diag.Code != token.InvalidJSONDocument || diag.Message != r.failure.message {
				t.Fatalf("strict: %v", f)
			}
		})
	}
}
func TestTypedJSONDetailsDetached(t *testing.T) {
	r := documentTry(&machine{}, `{"a/b~":1,"a/b~":2}`)
	f := registerTypedJSONResult(&module{native: map[string]builtin{}}).native["Details"]
	d := func(r inputResult) *ordered { return f(&machine{}, token.Pos{}, []any{r}).(*ordered) }
	first := d(r)
	e := first.items["errors"].(*list).boxed[0].(*ordered)
	if e.items["path"] != "/a~1b~0" || e.items["code"] != "duplicate_key" || e.items["start"] != int64(10) || e.items["end"] != int64(16) {
		t.Fatalf("details %+v", e.items)
	}
	e.put("code", "changed")
	first.put("truncated", true)
	second := d(r)
	if second.items["truncated"] != false || second.items["errors"].(*list).boxed[0].(*ordered).items["code"] != "duplicate_key" {
		t.Fatal("mutable diagnostic alias")
	}
	for _, x := range []inputResult{{value: nil}, {failure: &inputFailure{code: "invalid_age", message: "invalid"}}} {
		if f(&machine{}, token.Pos{}, []any{x}) != nil {
			t.Fatal("invented details")
		}
	}
	long := strings.Repeat("😀/~", 400)
	r = documentTry(&machine{}, `{"`+long+`":}`)
	if d := r.failure.details; !d.pathTruncated || len(d.path) > maxDocumentPath || !strings.HasPrefix(d.path, "/😀~1~0") {
		t.Fatalf("path %+v", d)
	}
}
func TestTypedJSONLimits(t *testing.T) {
	for _, s := range []string{strings.Repeat(" ", sourceLimit+1), strings.Repeat("[", maxDocumentDepth+1) + "0" + strings.Repeat("]", maxDocumentDepth+1), "[" + strings.Repeat("0,", maxDocumentTokens-1) + "0]"} {
		_, f := captureJSON91(func() any { return documentTry(&machine{}, s) })
		d, ok := f.(*token.Diagnostic)
		if !ok || d.Code != token.JSONDocumentLimit {
			t.Fatalf("limit: %v", f)
		}
	}
	s := `{"x":[1,2,"foo"]}`
	m := &machine{}
	doc := parseDocument(m, token.Pos{}, s)
	cost := m.steps
	if cost <= 0 {
		t.Fatal("unmetered")
	}
	m = &machine{stepBudgetDelta: cost - DefaultRunSteps}
	if got := parseDocument(m, token.Pos{}, s); !reflect.DeepEqual(got, doc) || m.steps != cost {
		t.Fatal("exact budget")
	}
	_, f := captureJSON91(func() any { return documentTry(&machine{stepBudgetDelta: cost - 1 - DefaultRunSteps}, s) })
	if d, ok := f.(*token.Diagnostic); !ok || d.Code != token.StepLimit {
		t.Fatalf("step failure %v", f)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, f = captureJSON91(func() any { return documentTry(&machine{embedded: &embeddedRun{ctx: ctx, done: ctx.Done()}}, s) })
	if _, ok := f.(embeddedCancellation); !ok {
		t.Fatalf("cancellation caught: %v", f)
	}
	meter := replStateMeter{budget: 16 << 20, seen: make(map[any]struct{})}
	before := meter.budget
	meter.visit(doc)
	once := meter.budget
	meter.visit(doc)
	if before-once != 96+len(doc.source)+doc.tokens.retainedBytes() || meter.budget != once {
		t.Fatal("retained size/alias accounting")
	}
}
func TestTypedJSONGuestAPI(t *testing.T) {
	src := `pkg main
import (enc/json, core/result)
fun Main() {
    let doc = json.Parse("123")
    Println(doc)
    let r = json.TryParse("{\"a\":1,\"a\":2}")
    Println(result.Code(r))
    let d = result.Details(r)
    Println(d["errors"][0]["path"])
    Println(d["errors"][0]["code"])
    Println(result.Details(result.Success(1)))
}`
	entry := source(t, t.TempDir(), "main.nutria", src)
	if ds := Check(entry, nil).Diagnostics; len(ds) != 0 {
		t.Fatal(ds)
	}
	for _, vm := range []bool{false, true} {
		if vm && !ExperimentalVMAvailable {
			continue
		}
		var out bytes.Buffer
		if err := RunWithOptions(entry, &out, RunOptions{ExperimentalBytecode: vm}); err != nil || out.String() != "<JSON Document>\ninvalid_json\n/a\nduplicate_key\nnull\n" {
			t.Fatalf("VM=%t %q %v", vm, out.String(), err)
		}
	}
	for _, expr := range []string{`json.Parse(1)`, `let _ = json.TryParse(1)`, `result.Details(1)`, `json.Parse()`} {
		e := source(t, t.TempDir(), "main.nutria", "pkg main\nimport (enc/json, core/result)\nfun Main() { "+expr+" }\n")
		ds := Check(e, nil).Diagnostics
		if len(ds) == 0 {
			t.Errorf("checker missed %s", expr)
		}
	}
}
func FuzzTypedJSONDocument(f *testing.F) {
	for _, s := range []string{`{}`, `[1,"hi",null]`, `{"x":"\uD83D\uDE00"}`, `{"x":1,"x":2}`, `"\ud800"`, "\xff", "1e99999999"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		if len(s) > 8192 {
			t.Skip()
		}
		v, failure := captureJSON91(func() any { return documentTry(&machine{}, s) })
		if failure != nil {
			if d, ok := failure.(*token.Diagnostic); ok && d.Code == token.JSONDocumentLimit {
				return
			}
			t.Fatalf("unexpected fatal error: %v", failure)
		}
		r := v.(inputResult)
		if r.failure != nil {
			return
		}
		if !json.Valid([]byte(s)) {
			t.Fatalf("accepted invalid JSON %q", s)
		}
		d := r.value.(*jsonDocument)
		for i := 0; i < d.tokens.count; i++ {
			v := d.tokens.at(i)
			if v.start > v.end || int(v.end) > len(s) || int(v.next) <= i || int(v.next) > d.tokens.count || !json.Valid([]byte(s[v.start:v.end])) {
				t.Fatalf("bad index %+v", v)
			}
		}
	})
}

var documentBenchSink any

func BenchmarkTypedJSONDocument(b *testing.B) {
	var numbers strings.Builder
	numbers.WriteByte('[')
	for i := 0; i < 53940; i++ {
		if i > 0 {
			numbers.WriteByte(',')
		}
		numbers.WriteString(strconv.Itoa(i))
	}
	numbers.WriteByte(']')
	finding := `{"severity":"medium","line":415,"path":"compiler/doc.go","message":"Validate this boundary","confidence":0.95,"labels":["contract","review"],"accepted":false}`
	items := "[" + strings.Repeat(finding+",", 999) + finding + "]"
	for _, v := range []struct{ name, s string }{{"single_finding", finding}, {"1000_findings", items}, {"53940_ints", numbers.String()}} {
		b.Run(v.name, func(b *testing.B) {
			for _, mode := range []string{"Loads", "Document"} {
				b.Run(mode, func(b *testing.B) {
					m := &machine{}
					b.ReportAllocs()
					b.SetBytes(int64(len(v.s)))
					b.ResetTimer()
					for i := 0; i < b.N; i++ {
						m.steps = 0
						if mode == "Loads" {
							documentBenchSink = m.decodeJSON(token.Pos{}, []byte(v.s))
						} else {
							documentBenchSink = parseDocument(m, token.Pos{}, v.s)
						}
					}
					b.StopTimer()
					b.ReportMetric(float64(m.steps), "steps/op")
					if doc, ok := documentBenchSink.(*jsonDocument); ok {
						b.ReportMetric(float64(96+len(doc.source)+doc.tokens.retainedBytes()), "retained-B")
					}
				})
			}
		})
	}
}
func TestTypedJSONIndexOracle(t *testing.T) {
	// Independent JSON grammar validation and subtree boundaries on generated
	// nested values; number lexemes are tested separately without conversion.
	for i := 0; i < 256; i++ {
		s := fmt.Sprintf(`{"v":[%d,{"name":"item-%d","flag":%t},null],"empty":{}}`, i, i, i%2 == 0)
		d := parseDocument(&machine{}, token.Pos{}, s)
		if !json.Valid([]byte(d.source)) {
			t.Fatal(s)
		}
		for j := 0; j < d.tokens.count; j++ {
			v := d.tokens.at(j)
			if !json.Valid([]byte(s[v.start:v.end])) || v.next <= uint32(j) {
				t.Fatalf("token %+v", v)
			}
		}
	}
}

func TestTypedJSONPageBoundaries(t *testing.T) {
	for _, n := range []int{1, 7, 8, 31, 32, 33, 287, 288, 289, 1024, maxDocumentTokens - 1} {
		s := "[" + strings.Repeat("0,", n-1) + "0]"
		d := parseDocument(&machine{}, token.Pos{}, s)
		if d.tokens.count != n+1 || d.tokens.capacity() > maxDocumentTokens || d.tokens.at(0).next != uint32(n+1) {
			t.Fatalf("bad capacity/index at %d: %d/%d", n, d.tokens.count, d.tokens.capacity())
		}
		for i := 1; i <= n; i++ {
			v := d.tokens.at(i)
			if v.kind != documentNumber || v.next != uint32(i+1) || v.start != uint32(2*i-1) || v.end != uint32(2*i) {
				t.Fatalf("index at %d/%d: %+v", i, n, v)
			}
		}
	}
	// Large discarded whitespace must not cause token-index preallocation.
	s := strings.Repeat(" ", sourceLimit-1) + "0"
	d := parseDocument(&machine{}, token.Pos{}, s)
	if d.tokens.count != 1 || d.tokens.capacity() != 8 {
		t.Fatalf("overallocated sparse input: %d", d.tokens.capacity())
	}
}

// Empty member names and multi-byte UTF-8 preceding an escaped duplicate
// require the duplicate key's byte span, not just its JSON Pointer.
func TestTypedJSONEscapedDuplicateSourceSpan(t *testing.T) {
	s := `{"é":0,"":[{"a/b~":1,"\u0061\/b\u007e":2}]}`
	r := documentTry(&machine{}, s)
	if r.failure == nil {
		t.Fatal("escaped duplicate accepted")
	}
	d := r.failure.details
	if d.code != "duplicate_key" || d.path != "//0/a~1b~0" || d.start != 22 || d.end != 39 || s[d.start:d.end] != `"\u0061\/b\u007e"` {
		t.Fatalf("wrong exact byte span: %+v", d)
	}
}

// A missing low-surrogate escape must not consume the next unrelated escape.
func TestTypedJSONUnpairedSurrogateSpan(t *testing.T) {
	for _, s := range []string{`"\ud800\n"`, `"\ud800\\"`, `"\ud800"`, `"\ud800\`, `"\ud800x"`} {
		r := documentTry(&machine{}, s)
		if r.failure == nil || r.failure.details == nil {
			t.Fatalf("%q: expected diagnostic", s)
		}
		d := r.failure.details
		if d.code != "invalid_surrogate" || d.start != 1 || d.end != 7 {
			t.Errorf("%q: got %s [%d,%d); want invalid_surrogate [1,7)", s, d.code, d.start, d.end)
		}
	}
}
