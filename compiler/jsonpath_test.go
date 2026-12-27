//go:build nutria_experimental_jsonpath

package compiler

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/nutria-lang/nutriac/token"
)

func jpTestQuery(data, query string, paths bool) (out *list, failure any) {
	defer func() { failure = recover() }()
	m := &machine{}
	v := m.decodeJSON(token.Pos{}, []byte(data))
	out = jsonPathQuery(paths, false)(m, token.Pos{}, []any{v, query}).(*list)
	return
}
func TestJSONPathCore(t *testing.T) {
	const data = `{"a":[{"x":null},{"x":false},{"x":10},{"x":10.0},{"x":9007199254740993},{"x":9007199254740992.0},{}],"b":[1,2,3,4],"c":{"'":2,"😀":3}}`
	for _, tc := range []struct{ q, want string }{
		{"$.a[?@.x].x", `[null,false,10,10.0,9007199254740993,9.007199254740992e+15]`},
		{"$.a[?@.x == 10].x", `[10,10.0]`},
		{"$.a[?@.x == 9007199254740993].x", `[9007199254740993]`},
		{"$.a[?@.x == null].x", `[null]`},
		{"$.a[? !@.x]", `[{}]`},
		{"$.b[::-1]", `[4,3,2,1]`},
		{"$.b[-3:-1]", `[2,3]`},
		{"$.b[::0]", `[]`},
		{"$.b[0,0,-1]", `[1,1,4]`},
		{"$.c['\\uD83D\\uDE00']", `[3]`},
		{"$..x", `[null,false,10,10.0,9007199254740993,9.007199254740992e+15]`},
		{"$.a[?count(@.*) == 0]", `[{}]`},
		{"$.a[?value(@.x) == 10].x", `[10,10.0]`},
		{"$.a[?length(@) == 0]", `[{}]`},
		{"$.a[?(@.x == 10 || @.x == null) && @.x].x", `[null,10,10.0]`},
	} {
		t.Run(tc.q, func(t *testing.T) {
			got, err := jpTestQuery(data, tc.q, false)
			if err != nil {
				t.Fatalf("%#v", err)
			}
			m := &machine{}
			if s := m.encodeJSON(token.Pos{}, got); s != tc.want {
				t.Fatalf("got %s want %s", s, tc.want)
			}
		})
	}
}
func TestJSONPathAPI(t *testing.T) {
	path := source(t, t.TempDir(), "main.nutria", `pkg main
import (enc/json as j, core/result, collections/list)
fun Main() {
    let child = [1]
    let doc = {"a":child, "b":child}
    let p = j.CompilePath("$.*")
    let values = j.Query(doc,p)
    list.Append(values[0],2)
    Println(j.Dumps(j.QueryPaths(doc,p)))
    Println(p)
    let bad = "$["
    Println(result.Code(j.TryQuery(doc,bad)))
    list.Append(child,doc)
    Println(result.Code(j.TryQuery(doc,p)))
}
`)
	if d := Check(path, nil).Diagnostics; len(d) != 0 {
		t.Fatal(d)
	}
	var b bytes.Buffer
	if err := Run(path, &b); err != nil {
		t.Fatal(err)
	}
	want := "[{\"path\":\"$['a']\",\"value\":[1,2]},{\"path\":\"$['b']\",\"value\":[1,2]}]\n<compiled JSONPath>\ninvalid_jsonpath\ninvalid_json_value\n"
	if b.String() != want {
		t.Fatalf("got %q want %q", b.String(), want)
	}
}
func TestJSONPathLiteralDiagnostics(t *testing.T) {
	path := source(t, t.TempDir(), "main.nutria", `pkg main
import enc/json as j
fun Main() {
    let _ = j.TryQuery({}, "$[?count(1) == 1]")
    let _ = j.CompilePath("$[?match(@, 'x')]")
    let _ = j.Query({}, "$[?@.* == 1]")
}
`)
	d := Check(path, nil).Diagnostics
	if len(d) != 3 {
		t.Fatalf("got %v", d)
	}
	for _, x := range d {
		if x.Code != token.InvalidJSONPath || !x.Range.Valid() {
			t.Fatal(x)
		}
	}
}
func TestJSONPathBudgetAndCancellation(t *testing.T) {
	for _, tc := range []struct {
		m    *machine
		v    any
		path string
	}{
		{&machine{stepBudgetDelta: 1 - DefaultRunSteps}, nil, "$"},
		{&machine{}, nil, strings.Repeat("x", jpPathLimit+1)},
		{&machine{}, &list{boxed: make([]any, jpDocumentNodes+1)}, "$"},
		{&machine{}, &list{boxed: make([]any, jpMatchLimit+1)}, "$[*]"},
	} {
		_, failure := captureJSON91(func() any { return jsonPathQuery(false, true)(tc.m, token.Pos{}, []any{tc.v, tc.path}) })
		if _, ok := failure.(*token.Diagnostic); !ok {
			t.Fatalf("resource error recovered: %#v", failure)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	m := &machine{embedded: &embeddedRun{ctx: ctx, done: ctx.Done()}}
	_, failure := captureJSON91(func() any { return jsonPathQuery(false, true)(m, token.Pos{}, []any{nil, "$"}) })
	if _, ok := failure.(embeddedCancellation); !ok || m.steps != 0 {
		t.Fatalf("%#v / %d", failure, m.steps)
	}
}
func TestJSONPathEffects(t *testing.T) {
	p := source(t, t.TempDir(), "main.nutria", `pkg main
import (enc/json, collections/list)
fun Select(doc) { return json.Query(doc,"$.*") }
fun Mutate(doc) { let xs = json.Query(doc,"$.*"); list.Append(xs[0],1) }
fun Main() {}
`)
	r, c := InspectEffects(p)
	if len(c.Diagnostics) > 0 {
		t.Fatal(c.Diagnostics)
	}
	for _, s := range r.Functions {
		if s.Name == "Select" && (!s.Pure || !s.MayFail || s.Unknown) {
			t.Fatal(s)
		}
		if s.Name == "Mutate" && !reflect.DeepEqual(s.Effects, []string{"mutation.shared"}) {
			t.Fatal(s)
		}
	}
}

// Optional external compliance harness. Set NUTRIA_JSONPATH_CTS to an exact
// upstream cts.json; validate both result values and normalized paths.
func TestJSONPathCTS(t *testing.T) {
	path := os.Getenv("NUTRIA_JSONPATH_CTS")
	if path == "" {
		t.Skip("set NUTRIA_JSONPATH_CTS to pinned upstream cts.json")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var suite struct {
		Tests []struct {
			Name     string
			Selector string
			Tags     []string
			Invalid  bool `json:"invalid_selector"`
			Document json.RawMessage
			Result   json.RawMessage
			Paths    []string `json:"result_paths"`
			Results  []json.RawMessage
			AllPaths [][]string `json:"results_paths"`
		}
	}
	if err = json.Unmarshal(raw, &suite); err != nil {
		t.Fatal(err)
	}
	if len(suite.Tests) == 0 {
		t.Fatal("JSONPath compliance fixture contains no test cases")
	}
	if expected := os.Getenv("NUTRIA_JSONPATH_CTS_EXPECTED_CASES"); expected != "" && expected != fmt.Sprint(len(suite.Tests)) {
		t.Fatalf("JSONPath compliance fixture has %d cases; expected %s", len(suite.Tests), expected)
	}
	passed, skipped, regexInvalid, failed := 0, 0, 0, 0
	for _, tc := range suite.Tests {
		p, err := parseJSONPath(tc.Selector)
		if tc.Invalid {
			if err != nil {
				regex := false
				for _, tag := range tc.Tags {
					if tag == "match" || tag == "search" {
						regex = true
					}
				}
				if regex {
					regexInvalid++
				} else {
					passed++
				}
				continue
			}
			failed++
			t.Errorf("invalid accepted: %s: %q", tc.Name, tc.Selector)
			continue
		}
		if err != nil {
			if strings.Contains(err.message, "I-Regexp deferred") {
				skipped++
				continue
			}
			failed++
			t.Errorf("valid rejected: %s: %q: %v", tc.Name, tc.Selector, err.message)
			continue
		}
		m := &machine{}
		at := token.Pos{}
		_, panicValue := captureJSON91(func() any {
			data := m.decodeJSON(at, tc.Document)
			e := jpEvaluator{m: m, at: at, root: data, bytes: jpBytesLimit}
			e.validate(data, 0, make(map[any]bool))
			got := e.run(p, data, true)
			values := &list{boxed: make([]any, len(got))}
			paths := make([]string, len(got))
			for i, n := range got {
				values.boxed[i] = n.value
				paths[i] = n.path
			}
			opts, ps := tc.Results, tc.AllPaths
			if tc.Result != nil {
				opts, ps = []json.RawMessage{tc.Result}, [][]string{tc.Paths}
			}
			for i, o := range opts {
				expected := m.decodeJSON(at, o)
				if equalJSON91(values, expected) && reflect.DeepEqual(paths, ps[i]) {
					return true
				}
			}
			panic(fmt.Sprintf("result paths=%v values=%s expected paths=%v values=%s", paths, m.encodeJSON(at, values), ps, opts))
		})
		if panicValue != nil {
			failed++
			t.Errorf("%s: %q: %v", tc.Name, tc.Selector, panicValue)
		} else {
			passed++
		}
	}
	t.Logf("CTS nonregex_passed=%d valid_regex_deferred=%d invalid_regex_rejected=%d failed=%d total=%d", passed, skipped, regexInvalid, failed, len(suite.Tests))
}
func FuzzJSONPathParser(f *testing.F) {
	for _, s := range []string{"$", "$..a[?@ > 1]", "$[?count(@.*)==1]", "$['\\uD800']", "$[::0]"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		p, err := parseJSONPath(s)
		if err == nil && p == nil {
			t.Fatal("nil plan")
		}
	})
}

func TestJSONPathRejectsIncompatibleGraph(t *testing.T) {
	for _, v := range []any{
		math.Inf(1), math.NaN(), string([]byte{0xff}), newOrdered(true),
		&ordered{keys: []any{int64(1)}, items: map[any]any{int64(1): "x"}},
		&ordered{keys: []any{string([]byte{0xff})}, items: map[any]any{string([]byte{0xff}): 1}},
	} {
		m := machine{}
		r := jsonPathQuery(false, true)(&m, token.Pos{}, []any{v, "$"}).(inputResult)
		if r.failure == nil || r.failure.code != "invalid_json_value" {
			t.Fatalf("accepted invalid data: %#v", r)
		}
	}
}
func TestJSONPathAdversarialLimits(t *testing.T) {
	data := &list{boxed: make([]any, 2048)}
	m := machine{}
	for i := range data.boxed {
		data.boxed[i] = &list{boxed: []any{int64(1), int64(2)}}
	}
	for _, q := range []string{"$..*..*..*..*..*", "$[*][*,*,*,*,*,*,*,*,*,*,*,*,*,*,*,*,*,*]"} {
		// Lower the normal budget to demonstrate fatal denial, not a partial List.
		m = machine{stepBudgetDelta: 20000 - DefaultRunSteps}
		_, fail := captureJSON91(func() any { return jsonPathQuery(false, true)(&m, token.Pos{}, []any{data, q}) })
		if _, ok := fail.(*token.Diagnostic); !ok {
			t.Fatalf("expected fatal budget error: %v", fail)
		}
	}
}
func TestJSONPathParallelProof(t *testing.T) {
	if !parallelExperimentEnabled {
		t.Skip("parallel disabled by build profile")
	}
	p := source(t, t.TempDir(), "main.nutria", `pkg main
import (enc/json, collections/list)
fun Select(x) { return Len(json.Query(x,"$")) }
fun Main() { Println(list.ParallelMap([1,2,3],Select)) }
`)
	err := Run(p, &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "provably pure callback") {
		t.Fatalf("unexpected worker eligibility: %v", err)
	}
}
func FuzzJSONPathEval(f *testing.F) {
	f.Add(`{"a":[1,2,null]}`, "$..*")
	f.Add(`[{"a":null},{}]`, "$[?@.a]")
	f.Fuzz(func(t *testing.T, src, path string) {
		if len(src) > 4096 || len(path) > 512 || !json.Valid([]byte(src)) {
			t.Skip()
		}
		p, err := parseJSONPath(path)
		if err != nil {
			t.Skip()
		}
		var want []any
		run := func(paths bool) (result []any, failure any) {
			defer func() { failure = recover() }()
			m := machine{}
			at := token.Pos{}
			v := m.decodeJSON(at, []byte(src))
			e := jpEvaluator{m: &m, at: at, root: v, bytes: jpBytesLimit}
			e.validate(v, 0, make(map[any]bool))
			for _, n := range e.run(p, v, paths) {
				result = append(result, n.value)
			}
			return
		}
		want, err1 := run(false)
		got, err2 := run(true)
		for _, err := range []any{err1, err2} {
			switch err.(type) {
			case nil, *inputFailure, *token.Diagnostic:
			default:
				t.Fatalf("unexpected panic: %v", err)
			}
		}
		if err1 == nil && err2 == nil {
			// The test oracle must not consume the guest query's budget.
			if !reflect.DeepEqual(want, got) {
				t.Fatal("value/path query disagreement")
			}
		}
	})
}

func TestJSONPathSharedGraphOccurrences(t *testing.T) {
	leaf := newOrdered(false)
	leaf.put("id", int64(42))
	doc := newOrdered(false)
	doc.put("left", leaf)
	doc.put("right", leaf)
	m := machine{}
	hits := jsonPathQuery(true, false)(&m, token.Pos{}, []any{doc, "$..id"}).(*list)
	if len(hits.boxed) != 2 {
		t.Fatalf("aliased nodes were deduplicated: %v", hits)
	}
	for i, path := range []string{"$['left']['id']", "$['right']['id']"} {
		hit := hits.boxed[i].(*ordered)
		if hit.items["path"] != path || hit.items["value"] != int64(42) {
			t.Fatalf("wrong occurrence: %v", hit)
		}
	}
	// Sixteen physical list allocations represent 131071 expanded nodes.
	// The validation and descendant traversal must meter occurrences,
	// including walks with no matches and nested filter queries.
	var dag any = int64(0)
	for i := 0; i < 16; i++ {
		dag = &list{boxed: []any{dag, dag}}
	}
	for _, tc := range []struct {
		input any
		path  string
	}{
		{dag, "$..id"},
		{&list{boxed: []any{dag}}, "$[?count(@..id)>0]"},
	} {
		m = machine{}
		out := jsonPathQuery(false, false)(&m, token.Pos{}, []any{tc.input, tc.path}).(*list)
		if len(out.boxed) != 0 || m.steps <= 300000 {
			t.Fatalf("empty walk wasn't metered: %d steps, %v", m.steps, out.boxed)
		}
		m = machine{stepBudgetDelta: 150000 - DefaultRunSteps}
		_, fail := captureJSON91(func() any { return jsonPathQuery(false, true)(&m, token.Pos{}, []any{tc.input, tc.path}) })
		if _, ok := fail.(*token.Diagnostic); !ok {
			t.Fatalf("shared empty walk bypassed budget: %#v", fail)
		}
	}
}

// Repeated scans of a shared root string must debit the hard byte allowance,
// not just the ordinary step meter. Exercise both string operators and
// repeated dictionary-key lookups in structural equality.
func TestJSONPathRepeatedStringWorkLimit(t *testing.T) {
	for _, tc := range []struct {
		name, query string
	}{
		{"length", "$.rows[?length($.long)>0]"},
		{"ordering", "$.rows[?$.long<$.other]"},
		{"equality", "$.rows[?$.long!=$.other]"},
		{"dictionary keys", "$.rows[?$.target==$.target]"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, n := range []int{20, 40} {
				long := strings.Repeat("a", (256<<10)-1)
				doc := newOrdered(false)
				doc.put("rows", &list{boxed: make([]any, n)})
				doc.put("long", long+"a")
				doc.put("other", long+"b")
				target := newOrdered(false)
				target.put(long, int64(1))
				doc.put("target", target)
				m := &machine{stepBudgetDelta: 10_000_000 - DefaultRunSteps}
				got, failure := captureJSON91(func() any { return jsonPathQuery(false, n == 40)(m, token.Pos{}, []any{doc, tc.query}) })
				if n == 20 {
					if failure != nil || len(got.(*list).boxed) != n {
						t.Fatalf("below limit: %v", failure)
					}
				} else {
					d, ok := failure.(*token.Diagnostic)
					if !ok || !strings.Contains(fmt.Sprint(d), "byte work/materialization limit exceeded") {
						t.Fatalf("above limit: %v", failure)
					}
				}
			}
		})
	}
}

// Normalize exact escaped lengths, charge the sizing scan before it starts,
// and reject byte-budget exhaustion before growing a path buffer.
func TestJSONPathNormalizedPathBudget(t *testing.T) {
	for _, tc := range []struct{ key, want string }{
		{"plain", "$['plain']"},
		{"", "$['']"},
		{"café😀", "$['café😀']"},
		{"'\\\b\f\n\r\t\x00\x1f😀", "$['\\'\\\\\\b\\f\\n\\r\\t\\u0000\\u001f😀']"},
		{strings.Repeat("\x01", 900_000), "$['" + strings.Repeat("\\u0001", 900_000) + "']"},
	} {
		cost := len(tc.key) + len(tc.want)
		m := &machine{stepBudgetDelta: 10_000_000 - DefaultRunSteps}
		e := jpEvaluator{m: m, bytes: cost}
		got := e.child(jpNode{path: "$"}, tc.key, int64(1), true)
		if got.path != tc.want || e.bytes != 0 || got.value != int64(1) {
			t.Fatalf("path or debit mismatch for %d-byte key: remaining=%d", len(tc.key), e.bytes)
		}
		for _, budget := range []int{len(tc.key) - 1, cost - 1} {
			if budget < 0 {
				continue
			}
			e := jpEvaluator{m: &machine{stepBudgetDelta: 10_000_000 - DefaultRunSteps}, bytes: budget}
			_, failure := captureJSON91(func() any { return e.child(jpNode{path: "$"}, tc.key, int64(1), true) })
			if d, ok := failure.(*token.Diagnostic); !ok || !strings.Contains(fmt.Sprint(d), "byte work/materialization limit exceeded") {
				t.Fatalf("expected fatal byte limit for budget %d; got %v", budget, failure)
			}
		}
	}

	// A one-million-byte key whose characters expand sixfold exceeds the
	// combined input-validation, lookup, sizing, and path-output allowance.
	for _, n := range []int{900_000, 1_000_000} {
		doc := newOrdered(false)
		doc.put(strings.Repeat("\x01", n), int64(1))
		m := &machine{stepBudgetDelta: 10_000_000 - DefaultRunSteps}
		got, failure := captureJSON91(func() any {
			return jsonPathQuery(true, n == 1_000_000)(m, token.Pos{}, []any{doc, "$.*"})
		})
		if n == 900_000 {
			if failure != nil || len(got.(*list).boxed) != 1 {
				t.Fatalf("valid bounded path failed: %v", failure)
			}
		} else if d, ok := failure.(*token.Diagnostic); !ok || !strings.Contains(fmt.Sprint(d), "byte work/materialization limit exceeded") {
			t.Fatalf("expected fatal byte limit through TryQueryPaths: %v", failure)
		}
	}
}
