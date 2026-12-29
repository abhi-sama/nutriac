//go:build !js && !wasip1

package compiler

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"reflect"
	"strings"
	"testing"

	"github.com/nutria-lang/nutriac/lexer"
	"github.com/nutria-lang/nutriac/token"
)

// This experiment is test-only. It uses the unchanged #125 state-machine
// model and representative fixture; it does not add a prepared public API.
const matchedWrapper = `
fun MatchedScalars(a: List) Tuple {
    return (State { phase: DecodePhase(a[2]), revision: a[3], evidence: Evidence { revision: a[4], coverage: DecodeCoverage(a[5]) }, finding: Finding { revision: a[6], id: a[7], status: DecodeStatus(a[8]), published: a[9] == "true", resolved: a[10] == "true" }, approved: a[11] == "true" }, Event { kind: DecodeEventKind(a[12]), revision: a[13], id: a[14] })
}
fun MatchedInput(a: List) Tuple {
    if a[0] == "json" {
        let row = json.Loads(a[2])[0]
        return (DecodeState(row["state"]), DecodeEvent(row["event"]))
    }
    if a[0] == "scalar" { return MatchedScalars(a) }
    let (s, e, _, _, _, _) = MatchedFixture()
    return (s, e)
}
fun MatchedEval(s: State, e: Event) Tuple {
    match Step(s, e) {
        ok(pair) {
            let (next, action) = pair
            return (true, "", next, action, TransitionInvariant(s, e, next, action, true))
        }
        err(code, _) -> return (false, code, s, Noop(), TransitionInvariant(s, e, s, Noop(), false))
    }
}
fun MatchedCheck(outcome: Tuple) Bool {
    let (_, _, accepted, code, next, action) = MatchedFixture()
    return outcome == (accepted, code, next, action, true)
}
fun MatchedEncode(outcome: Tuple) Dict {
    let (accepted, code, next, action, invariant) = outcome
    return {"accepted": accepted, "code": code, "next": EncodeState(next), "action": EncodeAction(action), "invariant": invariant}
}
fun Main() {
    let args = cli.Args()
    let (s, e) = MatchedInput(args)
    let outcome = MatchedEval(s, e)
    if !MatchedCheck(outcome) { cli.Fail("matched fixture mismatch") }
    if args[1] == "bool" { Println(true); return }
    Println(json.Dumps(MatchedEncode(outcome)))
}
`

type embeddingPath struct {
	name       string
	source     string
	args       []string
	jsonOutput bool
}

func matchedEmbeddingPaths(t testing.TB) ([]embeddingPath, string) {
	t.Helper()
	wire := smvRead(t, "wire.nutria")
	scalarSource := smvRead(t, "cost-single.nutria.txt")
	// The scalar snapshot pins the historical model, even if the live experiment
	// grows new domain guards. It ends the model with one extra newline.
	modelEnd := strings.Index(scalarSource, "\nfun CostCheck(")
	if modelEnd < 0 {
		t.Fatal("historic model boundary missing")
	}
	model := scalarSource[:modelEnd]
	wireSource := model + "\n" + wire
	input := smvRead(t, "cost-input-1.json")
	// Reuse exactly the independently specified pinned representative tuple.
	startMarker := "fun Main() { Println(CostCheck("
	start := strings.Index(scalarSource, startMarker)
	endMarker := ")) }"
	end := strings.LastIndex(scalarSource, endMarker)
	wireMain := strings.LastIndex(wire, "fun Main() {")
	if start < 0 || end <= start || wireMain < 0 || strings.TrimSpace(scalarSource[end+len(endMarker):]) != "" {
		t.Fatal("pinned source shape changed")
	}
	row := scalarSource[start+len(startMarker) : end]
	source := model + "\n" + wire[:wireMain] + "\nfun MatchedFixture() Tuple { return " + row + " }\n" + matchedWrapper
	// Read flat scalar strings from the exact same pinned JSON (not another
	// manually chosen fixture). Encoding is setup, not in the timed loop.
	var cases []struct {
		State struct {
			Phase, Revision string
			Evidence        struct{ Revision, Coverage string }
			Finding         struct {
				Revision, ID, Status string
				Published, Resolved  bool
			}
			Approved bool
		}
		Event struct{ Kind, Revision, ID string }
	}
	if err := json.Unmarshal([]byte(input), &cases); err != nil || len(cases) != 1 {
		t.Fatalf("representative input: %v; count=%d", err, len(cases))
	}
	c := cases[0]
	scalarArgs := []string{c.State.Phase, c.State.Revision, c.State.Evidence.Revision, c.State.Evidence.Coverage, c.State.Finding.Revision, c.State.Finding.ID, c.State.Finding.Status, fmt.Sprint(c.State.Finding.Published), fmt.Sprint(c.State.Finding.Resolved), fmt.Sprint(c.State.Approved), c.Event.Kind, c.Event.Revision, c.Event.ID}
	paths := []embeddingPath{{"OriginalScalar", scalarSource, nil, false}, {"OriginalWire", wireSource, []string{input}, true}}
	for _, mode := range []string{"direct", "scalar", "json"} {
		for _, out := range []string{"bool", "json"} {
			args := []string{mode, out}
			switch mode {
			case "json":
				args = append(args, input)
			case "scalar":
				args = append(args, scalarArgs...)
			}
			paths = append(paths, embeddingPath{"Matched_" + mode + "_" + out, source, args, out == "json"})
		}
	}
	return paths, smvRead(t, "cost-output-1.json")
}

func matchedOutput(t testing.TB, path embeddingPath, actual, expectedJSON string) {
	t.Helper()
	if !path.jsonOutput {
		if actual != "true\n" {
			t.Fatalf("%s: %q", path.name, actual)
		}
		return
	}
	var expected, got any
	if err := json.Unmarshal([]byte(expectedJSON), &expected); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte("["+strings.TrimSpace(actual)+"]"), &got); err != nil || !reflect.DeepEqual(got, expected) {
		t.Fatalf("%s output mismatch: %v %q", path.name, err, actual)
	}
}

func TestMatchedEmbeddingParity(t *testing.T) {
	paths, want := matchedEmbeddingPaths(t)
	at := token.Pos{File: "embedded.nutria", Line: 1, Column: 1}
	var exactJSON string
	wantSteps := []int{188, 659, 572, 705, 623, 756, 643, 776}
	if len(paths) != len(wantSteps) {
		t.Fatal("unexpected benchmark grid")
	}
	for i, path := range paths {
		f := smvParse(t, path.source)
		tokens, err := lexer.Scan("embedded.nutria", path.source)
		if err != nil {
			t.Fatal(err)
		}
		m, p := smvLink(f, false)
		var internal, public bytes.Buffer
		m.out, m.scriptArgs = &internal, path.args
		m.call(p.funcs["Main"], at, nil)
		if m.steps != wantSteps[i] {
			t.Fatalf("%s: billed steps %d != %d", path.name, m.steps, wantSteps[i])
		}
		if err := RunEmbedded(context.Background(), EmbeddedOptions{Source: path.source, Args: path.args, Stdout: &public}); err != nil {
			t.Fatal(err)
		}
		matchedOutput(t, path, public.String(), want)
		if internal.String() != public.String() {
			t.Fatalf("%s: internal/public mismatch", path.name)
		}
		if path.jsonOutput {
			if exactJSON == "" {
				exactJSON = public.String()
			}
			if exactJSON != public.String() {
				t.Fatalf("%s: differing JSON bytes", path.name)
			}
		}
		argBytes := 0
		for _, a := range path.args {
			argBytes += len(a)
		}
		t.Logf("%s source=%d bytes tokens=%d functions=%d args=%d/%d bytes output=%d bytes steps=%d", path.name, len(path.source), len(tokens), len(f.Functions), len(path.args), argBytes, public.Len(), m.steps)
	}
}

func BenchmarkMatchedEmbedding(b *testing.B) {
	paths, want := matchedEmbeddingPaths(b)
	at := token.Pos{File: "embedded.nutria", Line: 1, Column: 1}
	// Separate source costs; a new AST every link, not a mutated cached AST.
	for _, path := range []embeddingPath{paths[0], paths[1], paths[2]} {
		b.Run(path.name+"/Parse", func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				smvAST = smvParse(b, path.source)
			}
		})
		b.Run(path.name+"/Link", func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				b.StopTimer()
				f := smvParse(b, path.source)
				b.StartTimer()
				m, _ := smvLink(f, false)
				smvSink = m
			}
		})
	}
	// Original and matched paths: all receive fresh writer and validate exact
	// golden output outside measured intervals.
	for _, path := range paths {
		b.Run(path.name+"/Public", func(b *testing.B) {
			b.ReportAllocs()
			var w bytes.Buffer
			for i := 0; i < b.N; i++ {
				w = bytes.Buffer{}
				if err := RunEmbedded(context.Background(), EmbeddedOptions{Source: path.source, Args: path.args, Stdout: &w}); err != nil {
					b.Fatal(err)
				}
			}
			b.StopTimer()
			matchedOutput(b, path, w.String(), want)
		})
		b.Run(path.name+"/PreparedMain", func(b *testing.B) {
			m, p := smvLink(smvParse(b, path.source), false)
			m.scriptArgs = path.args
			b.ReportAllocs()
			var w bytes.Buffer
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				m.steps, m.written = 0, 0
				w = bytes.Buffer{}
				m.out = &w
				m.call(p.funcs["Main"], at, nil)
			}
			b.StopTimer()
			matchedOutput(b, path, w.String(), want)
			b.ReportMetric(float64(m.steps), "steps/op")
		})
	}
	// Fresh internal vs public path and captured vs discarded output. All
	// options/argument checks and copy of script Args are in the public path.
	for _, path := range []embeddingPath{paths[0], paths[1], paths[3], paths[5], paths[7]} {
		b.Run(path.name+"/PrivateFresh", func(b *testing.B) {
			b.ReportAllocs()
			var w bytes.Buffer
			steps := 0
			for i := 0; i < b.N; i++ {
				m, p := smvLink(smvParse(b, path.source), false)
				w = bytes.Buffer{}
				m.out, m.scriptArgs = &w, path.args
				m.call(p.funcs["Main"], at, nil)
				steps = m.steps
			}
			b.StopTimer()
			matchedOutput(b, path, w.String(), want)
			b.ReportMetric(float64(steps), "steps/op")
		})
		b.Run(path.name+"/PreparedDiscard", func(b *testing.B) {
			m, p := smvLink(smvParse(b, path.source), false)
			m.scriptArgs, m.out = path.args, io.Discard
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				m.steps, m.written = 0, 0
				m.call(p.funcs["Main"], at, nil)
			}
			b.StopTimer()
			b.ReportMetric(float64(m.steps), "steps/op")
		})
	}
	// Matched phase isolation uses the actual functions from that same source,
	// with arguments/results prepared before the measured interval. The input
	// stage includes record conversion and actual interpreter function calls;
	// it excludes cli.Args list construction and output handling.
	m, p := smvLink(smvParse(b, paths[2].source), false)
	f := p.funcs
	stepsRun := func(name string, args []any) {
		b.Run("Stage/"+name, func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				m.steps, m.written = 0, 0
				smvSink = m.call(f[name], at, args)
			}
			b.StopTimer()
			b.ReportMetric(float64(m.steps), "steps/op")
		})
	}
	for _, path := range []embeddingPath{paths[3], paths[5], paths[7]} {
		args := make([]any, len(path.args))
		for i, a := range path.args {
			args[i] = a
		}
		inputArgs := []any{&list{boxed: args}}
		b.Run("Stage/Input_"+path.name, func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				m.steps, m.written = 0, 0
				smvSink = m.call(f["MatchedInput"], at, inputArgs)
			}
			b.StopTimer()
			b.ReportMetric(float64(m.steps), "steps/op")
		})
	}
	args := make([]any, len(paths[7].args))
	for i, a := range paths[7].args {
		args[i] = a
	}
	pair := m.call(f["MatchedInput"], at, []any{&list{boxed: args}}).(*tupleValue)
	outcome := m.call(f["MatchedEval"], at, pair.items)
	encoded := m.call(f["MatchedEncode"], at, []any{outcome})
	stepsRun("MatchedEval", pair.items)
	stepsRun("MatchedCheck", []any{outcome})
	stepsRun("MatchedEncode", []any{outcome})
	b.Run("Stage/JSONDumps", func(b *testing.B) {
		b.ReportAllocs()
		var got string
		for i := 0; i < b.N; i++ {
			m.steps, m.written = 0, 0
			got = m.encodeJSON(at, encoded)
		}
		b.StopTimer()
		smvSink = got
		matchedOutput(b, paths[7], got, want)
		b.ReportMetric(float64(m.steps), "steps/op")
	})
}
