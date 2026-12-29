//go:build nutria_experimental_prepared_program && !js && !wasip1

package main

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"

	nutria "github.com/nutria-lang/nutriac"
	"github.com/nutria-lang/nutriac/token"
)

//go:embed compiled-policy-typed.nutria.txt
var typedPolicyWrapper string

//go:embed compiled-policy-main.nutria.txt
var matchedMainWrapper string

func newMatchedPolicyEngine(model string) (*nutriaEngine, error) {
	model = strings.Replace(model, "import (core/result, enc/json, os/cli)", "import (core/result, enc/json, os/cli, collections/list)", 1)
	i := strings.LastIndex(trustedWire, "fun Main() {")
	if i < 0 {
		return nil, fmt.Errorf("missing wire Main")
	}
	return newNutriaEngineWithWire(model+"\n"+typedPolicyWrapper, trustedWire[:i]+matchedMainWrapper)
}

var enumVariants = map[string]map[string]string{
	"Phase":         {"open": "Open", "closed": "Closed"},
	"Coverage":      {"none": "None", "partial": "Partial", "complete": "Complete"},
	"FindingStatus": {"none": "None", "open": "Open", "fixed": "Fixed"},
	"EventKind":     {"push": "Push", "partial_receipt": "PartialReceipt", "complete_receipt": "CompleteReceipt", "finding": "Finding", "publish": "Publish", "verify_fix": "VerifyFix", "resolve_thread": "ResolveThread", "approve": "Approve", "close": "Close"},
	"ActionKind":    {"noop": "Noop", "publish": "Publish", "approve": "Approve"},
}

func enumData(kind, value string) nutria.ProgramEnum {
	return nutria.ProgramEnum{Type: "main." + kind, Variant: enumVariants[kind][value]}
}
func recordData(kind string, fields map[string]any) nutria.ProgramRecord {
	return nutria.ProgramRecord{Type: "main." + kind, Fields: fields}
}
func stateData(s State) nutria.ProgramRecord {
	return recordData("State", map[string]any{"phase": enumData("Phase", string(s.Phase)), "revision": s.Revision,
		"evidence": recordData("Evidence", map[string]any{"revision": s.Evidence.Revision, "coverage": enumData("Coverage", string(s.Evidence.Coverage))}),
		"finding":  recordData("Finding", map[string]any{"revision": s.Finding.Revision, "id": s.Finding.ID, "status": enumData("FindingStatus", string(s.Finding.Status)), "published": s.Finding.Published, "resolved": s.Finding.Resolved}), "approved": s.Approved})
}
func eventData(e Event) nutria.ProgramRecord {
	return recordData("Event", map[string]any{"kind": enumData("EventKind", string(e.Kind)), "revision": e.Revision, "id": e.ID})
}
func scalarData[T any](v any) (T, error) {
	x, ok := v.(T)
	if !ok {
		return x, fmt.Errorf("unexpected typed scalar %T", v)
	}
	return x, nil
}
func readRecordData(v any, kind string, n int) (map[string]any, error) {
	r, ok := v.(nutria.ProgramRecord)
	if !ok || r.Type != "main."+kind || len(r.Fields) != n {
		return nil, fmt.Errorf("invalid typed %s", kind)
	}
	return r.Fields, nil
}
func readEnumData(v any, kind string) (string, error) {
	e, ok := v.(nutria.ProgramEnum)
	if !ok || e.Type != "main."+kind {
		return "", fmt.Errorf("invalid typed %s", kind)
	}
	for label, variant := range enumVariants[kind] {
		if variant == e.Variant {
			return label, nil
		}
	}
	return "", fmt.Errorf("invalid variant of %s", kind)
}
func readStateData(v any) (s State, err error) {
	f, err := readRecordData(v, "State", 5)
	if err != nil {
		return s, err
	}
	phase, err := readEnumData(f["phase"], "Phase")
	if err != nil {
		return s, err
	}
	s.Phase = Phase(phase)
	if s.Revision, err = scalarData[string](f["revision"]); err != nil {
		return s, err
	}
	if s.Approved, err = scalarData[bool](f["approved"]); err != nil {
		return s, err
	}
	evidence, err := readRecordData(f["evidence"], "Evidence", 2)
	if err != nil {
		return s, err
	}
	if s.Evidence.Revision, err = scalarData[string](evidence["revision"]); err != nil {
		return s, err
	}
	coverage, err := readEnumData(evidence["coverage"], "Coverage")
	if err != nil {
		return s, err
	}
	s.Evidence.Coverage = Coverage(coverage)
	finding, err := readRecordData(f["finding"], "Finding", 5)
	if err != nil {
		return s, err
	}
	if s.Finding.Revision, err = scalarData[string](finding["revision"]); err != nil {
		return s, err
	}
	if s.Finding.ID, err = scalarData[string](finding["id"]); err != nil {
		return s, err
	}
	status, err := readEnumData(finding["status"], "FindingStatus")
	if err != nil {
		return s, err
	}
	s.Finding.Status = FindingStatus(status)
	if s.Finding.Published, err = scalarData[bool](finding["published"]); err != nil {
		return s, err
	}
	if s.Finding.Resolved, err = scalarData[bool](finding["resolved"]); err != nil {
		return s, err
	}
	return s, nil
}
func readActionData(v any) (a Action, err error) {
	f, err := readRecordData(v, "Action", 3)
	if err != nil {
		return a, err
	}
	kind, err := readEnumData(f["kind"], "ActionKind")
	if err != nil {
		return a, err
	}
	a.Kind = ActionKind(kind)
	if a.Revision, err = scalarData[string](f["revision"]); err != nil {
		return a, err
	}
	if a.ID, err = scalarData[string](f["id"]); err != nil {
		return a, err
	}
	return a, nil
}
func readOutcomeData(v any) (o Outcome, err error) {
	r, ok := v.(nutria.ProgramTuple)
	if !ok || len(r.Items) != 5 {
		return o, fmt.Errorf("invalid checked typed outcome")
	}
	if o.Accepted, err = scalarData[bool](r.Items[0]); err != nil {
		return o, err
	}
	if o.Code, err = scalarData[string](r.Items[1]); err != nil {
		return o, err
	}
	if o.Next, err = readStateData(r.Items[2]); err != nil {
		return o, err
	}
	if o.Action, err = readActionData(r.Items[3]); err != nil {
		return o, err
	}
	if o.Invariant, err = scalarData[bool](r.Items[4]); err != nil {
		return o, err
	}
	return o, nil
}

type matchedProgramEngine struct {
	program *nutria.Program
	hash    string
	typed   bool
	stats   nutria.ProgramStats
}

func (e *matchedProgramEngine) Name() string {
	if e.typed {
		return "typed-compiled"
	}
	return "json-compiled"
}
func (e *matchedProgramEngine) Snapshot() string { return e.hash }
func (e *matchedProgramEngine) meter(s nutria.ProgramStats) {
	e.stats.Steps += s.Steps
	e.stats.GuestSteps += s.GuestSteps
	e.stats.BoundarySteps += s.BoundarySteps
	e.stats.InputNodes += s.InputNodes
	e.stats.InputBytes += s.InputBytes
	e.stats.OutputNodes += s.OutputNodes
	e.stats.OutputBytes += s.OutputBytes
	e.stats.HostCalls += s.HostCalls
	e.stats.WrittenBytes += s.WrittenBytes
}
func (e *matchedProgramEngine) Run(ctx context.Context, cases []Case) ([]Outcome, error) {
	if !e.typed {
		return runWire(ctx, cases, func(ctx context.Context, opts nutria.RunOptions) error {
			r, err := e.program.Run(ctx, nutria.ProgramRunOptions{Entry: "Main", Args: opts.Args, Stdout: opts.Stdout})
			e.meter(r.Stats)
			return err
		})
	}
	if len(cases) > maxBatch {
		return nil, fmt.Errorf("batch cap exceeded")
	}
	if len(cases) == 0 {
		return []Outcome{}, nil
	}
	// Go materialization, typed boundary conversion, result validation and
	// checked Step/TransitionInvariant are all inside timing, just as the
	// JSON variant includes marshal/decode/framing and invariant work.
	opts := nutria.ProgramRunOptions{}
	if len(cases) == 1 {
		opts.Entry = "CheckedStep"
		opts.Inputs = []any{stateData(cases[0].State), eventData(cases[0].Event)}
	} else {
		rows := make([]any, len(cases))
		for i, c := range cases {
			rows[i] = nutria.ProgramTuple{Items: []any{stateData(c.State), eventData(c.Event)}}
		}
		opts.Entry = "CheckedBatch"
		opts.Inputs = []any{rows}
	}
	r, err := e.program.Run(ctx, opts)
	e.meter(r.Stats)
	if err != nil {
		return nil, err
	}
	var values []any
	if len(cases) == 1 {
		values = []any{r.Value}
	} else {
		var ok bool
		values, ok = r.Value.([]any)
		if !ok {
			return nil, fmt.Errorf("invalid typed outcome list")
		}
	}
	if len(values) != len(cases) {
		return nil, fmt.Errorf("invalid typed outcome count")
	}
	out := make([]Outcome, len(cases))
	for i, v := range values {
		o, err := readOutcomeData(v)
		if err != nil {
			return nil, err
		}
		out[i] = o
	}
	return out, nil
}
func compileMatched(ctx context.Context, n *nutriaEngine) (*nutria.Program, error) {
	return nutria.Compile(ctx, nutria.CompileOptions{Source: n.source, Entrypoints: []string{"Main", "Step", "CheckedStep", "CheckedBatch"}})
}
func TestTypedCompiledVerificationParity(t *testing.T) {
	ctx := context.Background()
	n, err := newMatchedPolicyEngine(modelSource)
	if err != nil {
		t.Fatal(err)
	}
	p, err := compileMatched(ctx, n)
	if err != nil {
		t.Fatal(err)
	}
	// Explicit pure-only allowlist for named entries; the same source has
	// an unexposed Main but the pure typed entrypoints are independently checked.
	pure, err := nutria.Compile(ctx, nutria.CompileOptions{Source: n.source, Entrypoints: []string{"Step", "CheckedStep", "CheckedBatch"}, AllowedEffects: []string{}})
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range []string{"", "Main"} {
		got, err := pure.Run(ctx, nutria.ProgramRunOptions{Entry: entry})
		var d *token.Diagnostic
		if !errors.As(err, &d) || d.Code != token.InvalidEmbedConfig || d.Message != "nutria: program entry not allowed: Main" || got.Stats != (nutria.ProgramStats{}) {
			t.Fatalf("unlisted Main (%q): %#v, %v", entry, got, err)
		}
	}
	for _, size := range []int{1, 64} {
		c, w := compiledCases(size)
		jsonEngine := &matchedProgramEngine{program: p, hash: n.hash}
		typedEngine := &matchedProgramEngine{program: p, hash: n.hash, typed: true}
		a, err := n.Run(ctx, c)
		if err != nil {
			t.Fatal(err)
		}
		b, err := jsonEngine.Run(ctx, c)
		if err != nil {
			t.Fatal(err)
		}
		v, err := typedEngine.Run(ctx, c)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(a, w) || !reflect.DeepEqual(b, w) || !reflect.DeepEqual(v, w) {
			t.Fatal("checked typed+JSON divergence")
		}
		t.Logf("same source %d transitions: JSON guest=%d total=%d; typed guest=%d boundary=%d total=%d nodes in/out=%d/%d text bytes in/out=%d/%d", size, jsonEngine.stats.GuestSteps, jsonEngine.stats.Steps, typedEngine.stats.GuestSteps, typedEngine.stats.BoundarySteps, typedEngine.stats.Steps, typedEngine.stats.InputNodes, typedEngine.stats.OutputNodes, typedEngine.stats.InputBytes, typedEngine.stats.OutputBytes)
	}
	// Direct Step returns a Result as data. Compare all independent
	// fixtures with the checked outcome, without JSON transport.
	for _, f := range fixtures() {
		r, err := pure.Run(ctx, nutria.ProgramRunOptions{Entry: "Step", Inputs: []any{stateData(f.Input.State), eventData(f.Input.Event)}})
		if err != nil {
			t.Fatal(err)
		}
		value, ok := r.Value.(nutria.ProgramResultValue)
		if !ok || value.OK != f.Expected.Accepted || value.Code != f.Expected.Code {
			t.Fatalf("direct Step result %+v", r)
		}
		if value.OK {
			pair, ok := value.Value.(nutria.ProgramTuple)
			if !ok || len(pair.Items) != 2 {
				t.Fatal("invalid Step success")
			}
			s, err := readStateData(pair.Items[0])
			if err != nil || s != f.Expected.Next {
				t.Fatal(err, s)
			}
			a, err := readActionData(pair.Items[1])
			if err != nil || a != f.Expected.Action {
				t.Fatal(err, a)
			}
		}
	}
	g := verify(ctx, goEngine{}, "", defaultLimits())
	ref := verify(ctx, n, "", defaultLimits())
	j := &matchedProgramEngine{program: p, hash: n.hash}
	v := &matchedProgramEngine{program: p, hash: n.hash, typed: true}
	jr, vr := verify(ctx, j, "", defaultLimits()), verify(ctx, v, "", defaultLimits())
	if ref.Status != "passed" || jr.Status != "passed" || vr.Status != "passed" || !reflect.DeepEqual(vr.TraceDigests, g.TraceDigests) {
		t.Fatal("typed checked verification failed", vr.Status, vr.Fatal)
	}
	sameCompiledReport(t, ref, jr)
	sameCompiledReport(t, ref, vr)
	t.Logf("full parity %d outcomes %d batches; JSON stats=%+v typed stats=%+v", vr.ExecutedTransitions, vr.Batches, j.stats, v.stats)
	for _, mutant := range mutations {
		t.Run(mutant, func(t *testing.T) {
			s, err := mutateNutria(modelSource, mutant)
			if err != nil {
				t.Fatal(err)
			}
			n, err := newMatchedPolicyEngine(s)
			if err != nil {
				t.Fatal(err)
			}
			p, err := compileMatched(ctx, n)
			if err != nil {
				t.Fatal(err)
			}
			e := &matchedProgramEngine{program: p, hash: n.hash, typed: true}
			r, g := verify(ctx, e, mutant, defaultLimits()), verify(ctx, goEngine{mutant}, mutant, defaultLimits())
			if r.Status != "failed" || r.Fatal != nil || r.Cutoff != "" || !reflect.DeepEqual(r.TraceDigests, g.TraceDigests) {
				t.Fatal("typed mutant divergence", mutant, r.Status, r.Fatal)
			}
			w := firstWitness(r)
			if w == nil {
				t.Fatal("missing witness")
			}
			if err := replay(ctx, e, *w); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func BenchmarkTypedProgram(b *testing.B) {
	ctx := context.Background()
	n, err := newMatchedPolicyEngine(modelSource)
	if err != nil {
		b.Fatal(err)
	}
	b.Run("CompileOnly", func(b *testing.B) {
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			p, err := compileMatched(ctx, n)
			if err != nil {
				b.Fatal(err)
			}
			compiledSink = p
		}
	})
	for _, size := range []int{1, 64} {
		c, w := compiledCases(size)
		b.Run(fmt.Sprintf("Batch%d", size), func(b *testing.B) {
			for _, mode := range []string{"FreshJSON", "ColdJSON", "WarmJSON", "ColdTyped", "WarmTyped"} {
				b.Run(mode, func(b *testing.B) {
					var e *matchedProgramEngine
					if mode == "WarmJSON" || mode == "WarmTyped" {
						p, err := compileMatched(ctx, n)
						if err != nil {
							b.Fatal(err)
						}
						e = &matchedProgramEngine{program: p, hash: n.hash, typed: mode == "WarmTyped"}
					}
					var got []Outcome
					// Keep a small fixed block of results, then validate every
					// invocation with the timer stopped. This amortizes timer /
					// allocation counter reads without retaining b.N results.
					var block [32][]Outcome
					var cumulative nutria.ProgramStats
					b.ReportAllocs()
					b.ResetTimer()
					for i := 0; i < b.N; i++ {
						switch mode {
						case "FreshJSON":
							got, err = n.Run(ctx, c)
						case "ColdJSON", "ColdTyped":
							var p *nutria.Program
							p, err = compileMatched(ctx, n)
							if err == nil {
								e = &matchedProgramEngine{program: p, hash: n.hash, typed: mode == "ColdTyped"}
								got, err = e.Run(ctx, c)
							}
						default:
							got, err = e.Run(ctx, c)
						}
						if err != nil {
							b.Fatal(err)
						}
						if mode == "ColdJSON" || mode == "ColdTyped" {
							cumulative.Steps += e.stats.Steps
							cumulative.GuestSteps += e.stats.GuestSteps
							cumulative.BoundarySteps += e.stats.BoundarySteps
						}
						slot := i % len(block)
						block[slot] = got
						if slot == len(block)-1 || i == b.N-1 {
							b.StopTimer()
							for j := 0; j <= slot; j++ {
								if !reflect.DeepEqual(block[j], w) {
									b.Fatalf("checked outcome mismatch at iteration %d", i-slot+j)
								}
								block[j] = nil
							}
							if i != b.N-1 {
								b.StartTimer()
							}
						}
					}
					if mode == "WarmJSON" || mode == "WarmTyped" {
						cumulative = e.stats
					}
					if mode != "FreshJSON" {
						b.ReportMetric(float64(cumulative.GuestSteps)/float64(b.N), "guest_steps/op")
						b.ReportMetric(float64(cumulative.BoundarySteps)/float64(b.N), "boundary_steps/op")
						b.ReportMetric(float64(cumulative.Steps)/float64(b.N), "steps/op")
					}
					b.ReportMetric(float64(size), "transitions/op")
					compiledSink = got
				})
			}
		})
	}
}
func BenchmarkTypedFullVerification(b *testing.B) {
	ctx := context.Background()
	n, err := newMatchedPolicyEngine(modelSource)
	if err != nil {
		b.Fatal(err)
	}
	for _, mode := range []string{"FreshJSON", "WarmJSON", "WarmTyped"} {
		b.Run(mode, func(b *testing.B) {
			var e Engine = n
			var compiled *matchedProgramEngine
			if mode != "FreshJSON" {
				p, err := compileMatched(ctx, n)
				if err != nil {
					b.Fatal(err)
				}
				compiled = &matchedProgramEngine{program: p, hash: n.hash, typed: mode == "WarmTyped"}
				e = compiled
			}
			b.ReportAllocs()
			b.ResetTimer()
			var r Report
			for i := 0; i < b.N; i++ {
				r = verify(ctx, e, "", defaultLimits())
				if r.Status != "passed" {
					b.Fatal(r.Status, r.Fatal)
				}
			}
			b.StopTimer()
			b.ReportMetric(float64(r.ExecutedTransitions), "transitions/op")
			b.ReportMetric(float64(r.Batches), "batches/op")
			if compiled != nil {
				b.ReportMetric(float64(compiled.stats.GuestSteps)/float64(b.N), "guest_steps/op")
				b.ReportMetric(float64(compiled.stats.BoundarySteps)/float64(b.N), "boundary_steps/op")
				b.ReportMetric(float64(compiled.stats.Steps)/float64(b.N), "steps/op")
			}
			compiledSink = r
		})
	}
}

func TestTypedProgramProcess(t *testing.T) {
	mode := os.Getenv("NUTRIA_TYPED_PROCESS")
	if mode == "" {
		t.Skip("process measurement only")
	}
	ctx := context.Background()
	n, err := newMatchedPolicyEngine(modelSource)
	if err != nil {
		t.Fatal(err)
	}
	var e Engine = n
	switch mode {
	case "fresh":
	case "json", "typed":
		p, err := compileMatched(ctx, n)
		if err != nil {
			t.Fatal(err)
		}
		e = &matchedProgramEngine{program: p, hash: n.hash, typed: mode == "typed"}
	default:
		t.Fatal("unknown mode")
	}
	switch os.Getenv("NUTRIA_TYPED_WORKLOAD") {
	case "full":
		r := verify(ctx, e, "", defaultLimits())
		if r.Status != "passed" {
			t.Fatal(r.Status, r.Fatal)
		}
		t.Logf("full verifier %d outcomes %d batches", r.ExecutedTransitions, r.Batches)
	case "single1000":
		c, w := compiledCases(1)
		for i := 0; i < 1000; i++ {
			got, err := e.Run(ctx, c)
			if err != nil || !reflect.DeepEqual(got, w) {
				t.Fatal(err, got)
			}
		}
		t.Log("1000 single calls")
	default:
		t.Fatal("unknown workload")
	}
}
