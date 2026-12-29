package main

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestModels(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	goReport := verify(ctx, goEngine{}, "", defaultLimits())
	if goReport.Status != "passed" {
		t.Fatalf("Go: %+v", goReport)
	}
	n, err := newNutriaEngine(modelSource)
	if err != nil {
		t.Fatal(err)
	}
	nutriaReport := verify(ctx, n, "", defaultLimits())
	if nutriaReport.Status != "passed" {
		t.Fatalf("Nutria: %+v", nutriaReport)
	}
	if !reflect.DeepEqual(goReport.TraceDigests, nutriaReport.TraceDigests) {
		t.Fatalf("actual transition traces differ: %v != %v", goReport.TraceDigests, nutriaReport.TraceDigests)
	}
	if goReport.ReachedStates != nutriaReport.ReachedStates || goReport.ReachedDepth != nutriaReport.ReachedDepth || goReport.Exhaustive.Checked != goReport.DeclaredStates*goReport.DeclaredEvents {
		t.Fatal("coverage differs")
	}
	t.Logf("states=%d/%d, events=%d, exhaustive=%d accepted=%d rejected=%d, reached=%d depth=%d bfs=%d; fixtures=%+v Go=%dus Nutria=%dus", goReport.DeclaredStates, goReport.DeclaredCandidates, goReport.DeclaredEvents, goReport.Exhaustive.Checked, goReport.Exhaustive.Accepted, goReport.Exhaustive.Rejected, goReport.ReachedStates, goReport.ReachedDepth, goReport.Reachability.Checked, goReport.Fixtures, goReport.ElapsedMicros, nutriaReport.ElapsedMicros)
	// Exactly the maximum reached depth must still prove exhausted closure.
	l := defaultLimits()
	l.MaxDepth = goReport.ReachedDepth
	if r := verify(ctx, goEngine{}, "", l); r.Status != "passed" || !r.Reachability.Complete {
		t.Fatalf("exact depth closure %+v", r)
	}
}
func TestLimitsNeverPass(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*Limits)
		reason string
	}{
		{"states", func(l *Limits) { l.MaxStates = 2 }, "state_limit"},
		{"depth", func(l *Limits) { l.MaxDepth = 0 }, "depth_limit"},
		{"transitions", func(l *Limits) { l.MaxTransitions = 20 }, "transition_budget"},
		{"batches", func(l *Limits) { l.MaxBatches = 1 }, "batch_budget"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			l := defaultLimits()
			tc.change(&l)
			r := verify(context.Background(), goEngine{}, "", l)
			if r.Status != "incomplete" || r.Complete || r.Cutoff != tc.reason || r.ReachedStates > l.MaxStates || r.ScheduledTransitions > l.MaxTransitions || r.Batches > l.MaxBatches {
				t.Fatalf("%+v", r)
			}
		})
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	r := verify(ctx, goEngine{}, "", defaultLimits())
	if r.Status != "incomplete" || r.Cutoff != "context_budget" {
		t.Fatalf("%+v", r)
	}
}
func TestEffectGateAndFatal(t *testing.T) {
	for _, tc := range []struct{ name, source, want string }{
		{"stdout", modelSource + `\nfun EffectLeak() { Println("bad") }`, "forbidden effect stdout.write"},
		{"shared", modelSource + `\nfun EffectLeak(xs: List) { xs[0] = 1 }`, "forbidden effect mutation.shared"},
		{"unknown", modelSource + `\nfun EffectLeak(f) { f() }`, "unknown effects"},
		{"entropy", strings.Replace(modelSource, "import (core/result, enc/json, os/cli)", "import (core/result, enc/json, os/cli, random)", 1) + `\nfun EffectLeak() { random.SystemSeed() }`, "random.read"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := strings.ReplaceAll(tc.source, `\n`, "\n")
			_, err := newNutriaEngine(src)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("expected %q, got %v", tc.want, err)
			}
		})
	}
	if _, err := newNutriaEngine(modelSource + "\nfun Private() List { let xs = [1]; xs[0] = 2; return xs }"); err != nil {
		t.Fatal(err)
	}
	src := strings.Replace(modelSource, "fun Step(s: State, e: Event) Result {", "fun Step(s: State, e: Event) Result {\n cli.Fail(\"fatal test\")\n", 1)
	n, err := newNutriaEngine(src)
	if err != nil {
		t.Fatal(err)
	}
	r := verify(context.Background(), n, "fatal", defaultLimits())
	if r.Status != "failed" || r.Fatal == nil || r.Fatal.Input == nil || !r.Fatal.ReplayConfirmed {
		t.Fatalf("fatal was not detected: %+v", r)
	}
}
func TestGoMutants(t *testing.T) {
	for _, m := range mutations {
		t.Run(m, func(t *testing.T) {
			g := goEngine{m}
			r := verify(context.Background(), g, m, defaultLimits())
			if r.Status != "failed" || r.Fatal != nil {
				t.Fatalf("mutant escaped: %+v", r)
			}
			w := firstWitness(r)
			if w == nil {
				t.Fatal("missing counterexample")
			}
			if err := replay(context.Background(), g, *w); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestNutriaMutants(t *testing.T) {
	for _, mutant := range mutations {
		t.Run(mutant, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			src, err := mutateNutria(modelSource, mutant)
			if err != nil {
				t.Fatal(err)
			}
			n, err := newNutriaEngine(src)
			if err != nil {
				t.Fatal(err)
			}
			r := verify(ctx, n, mutant, defaultLimits())
			g := verify(ctx, goEngine{mutant}, mutant, defaultLimits())
			if r.Status != "failed" || r.Fatal != nil || r.Cutoff != "" {
				t.Fatalf("mutant escaped or failed only infrastructure: %+v", r)
			}
			if !reflect.DeepEqual(r.TraceDigests, g.TraceDigests) {
				t.Fatalf("actual mutant traces differ: Nutria %v, Go %v", r.TraceDigests, g.TraceDigests)
			}
			w := firstWitness(r)
			if w == nil {
				t.Fatal("missing counterexample")
			}
			if err = replay(ctx, n, *w); err != nil {
				t.Fatal(err)
			}
			t.Logf("%s: %s, shortest=%t, trace length=%d, fixture mismatches=%d, single-step violations=%d", mutant, w.Reason, w.ShortestReachable, len(w.Trace), r.Fixtures.Mismatches, r.Exhaustive.Violations)
		})
	}
}

func TestStructuralIdentityAndWireShape(t *testing.T) {
	a := initial(revA)
	b := a
	b.Evidence = Evidence{revA, "partial"}
	c := b
	c.Finding = Finding{Revision: revA, ID: idA, Status: "open"}
	d := c
	d.Finding.ID = idB
	seen := map[State]bool{a: true, b: true, c: true, d: true}
	if len(seen) != 4 {
		t.Fatal("phase-only or omitted-field identity")
	}
	if _, err := decodeOutcome([]byte(`{"accepted":false,"code":"x","next":{},"action":{},"invariant":true}`)); err == nil {
		t.Fatal("wire accepted missing state fields")
	}
	n, err := newNutriaEngine(modelSource)
	if err != nil {
		t.Fatal(err)
	}
	invalid := initial(revA)
	invalid.Approved = true
	out, err := n.Run(context.Background(), []Case{{invalid, Event{"close", revA, ""}}})
	if err != nil || len(out) != 1 || out[0].Invariant {
		t.Fatalf("invalid state escaped Nutria invariant: %v, %v", out, err)
	}
}

func BenchmarkVerification(b *testing.B) {
	n, err := newNutriaEngine(modelSource)
	if err != nil {
		b.Fatal(err)
	}
	for _, engine := range []Engine{goEngine{}, n} {
		b.Run(engine.Name(), func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				r := verify(context.Background(), engine, "", defaultLimits())
				if r.Status != "passed" {
					b.Fatal(r.Status)
				}
				b.ReportMetric(float64(r.ExecutedTransitions), "transitions/op")
			}
		})
	}
}

func TestNutriaCutoffsAndReplayDivergence(t *testing.T) {
	n, err := newNutriaEngine(modelSource)
	if err != nil {
		t.Fatal(err)
	}
	l := defaultLimits()
	l.MaxTransitions = 20
	r := verify(context.Background(), n, "", l)
	if r.Status != "incomplete" || r.Complete || r.Cutoff != "transition_budget" || r.ScheduledTransitions != 20 {
		t.Fatalf("%+v", r)
	}
	src, err := mutateNutria(modelSource, "stale_evidence")
	if err != nil {
		t.Fatal(err)
	}
	broken, err := newNutriaEngine(src)
	if err != nil {
		t.Fatal(err)
	}
	bad := verify(context.Background(), broken, "stale_evidence", defaultLimits())
	w := firstWitness(bad)
	if w == nil || !w.ShortestReachable || len(w.Trace) != 4 {
		t.Fatalf("wrong shortest witness: %+v", w)
	}
	if err = replay(context.Background(), broken, *w); err != nil {
		t.Fatal(err)
	}
	if err = replay(context.Background(), n, *w); err == nil {
		t.Fatal("repaired model reproduced the mutant trace")
	}
}

// These direct outcomes must be rejected by the invariants themselves, not
// merely discovered because the independent expected fixture differs.
func TestAdmissionAndIndependentInvariants(t *testing.T) {
	byName := map[string]Fixture{}
	for _, f := range fixtures() {
		byName[f.Name] = f
	}
	baseline, err := newNutriaEngine(modelSource)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		mutant string
		names  []string
	}{
		{"event_domain", []string{"reject_unknown_push_revision", "reject_unknown_finding_id", "reject_empty_finding_id", "reject_unexpected_id"}},
		{"finding_conflict", []string{"conflicting_finding"}},
		{"invalid_idempotent_publish", []string{"reject_wrong_id_idempotent_publish", "reject_fixed_idempotent_publish", "reject_stale_idempotent_publish"}},
	} {
		t.Run(tc.mutant, func(t *testing.T) {
			source, err := mutateNutria(modelSource, tc.mutant)
			if err != nil {
				t.Fatal(err)
			}
			mutant, err := newNutriaEngine(source)
			if err != nil {
				t.Fatal(err)
			}
			for _, name := range tc.names {
				f, ok := byName[name]
				if !ok {
					t.Fatal("unknown fixture", name)
				}
				good, err := baseline.Run(context.Background(), []Case{f.Input})
				if err != nil || len(good) != 1 || good[0] != f.Expected {
					t.Fatalf("%s baseline: %v %v", name, good, err)
				}
				bad, err := mutant.Run(context.Background(), []Case{f.Input})
				if err != nil || len(bad) != 1 {
					t.Fatalf("%s mutant: %v %v", name, bad, err)
				}
				if !bad[0].Accepted || bad[0].Invariant || violation(f.Input, bad[0]) == "" {
					t.Fatalf("%s defective acceptance not independently rejected: %+v", name, bad[0])
				}
				goBad, err := (goEngine{tc.mutant}).Run(context.Background(), []Case{f.Input})
				if err != nil || len(goBad) != 1 || goBad[0] != bad[0] {
					t.Fatalf("%s Go/Nutria divergence: %v %v", name, goBad, err)
				}
			}
		})
	}
	// The single extra-domain fixture can replay, but a modified event or
	// invented independent expectation must never expand the declared boundary.
	g := goEngine{"event_domain"}
	r := verify(context.Background(), g, "event_domain", defaultLimits())
	w := firstWitness(r)
	if w == nil || w.Expected == nil || w.ShortestReachable {
		t.Fatalf("expected boundary fixture witness: %+v", w)
	}
	if err := replay(context.Background(), g, *w); err != nil {
		t.Fatal(err)
	}
	forged := *w
	forged.Trace = append([]TraceStep(nil), w.Trace...)
	forged.Trace[0].Input.Event.Revision = "another-outside-value"
	if err := replay(context.Background(), g, forged); err == nil {
		t.Fatal("accepted undeclared boundary event")
	}
}

func TestStrictWireDuplicateKeys(t *testing.T) {
	valid, _ := json.Marshal(accept(initial(revA)))
	ordinary := string(valid)
	if got, err := decodeOutcome(valid); err != nil || got != accept(initial(revA)) {
		t.Fatalf("valid output rejected: %+v %v", got, err)
	}
	for _, tc := range []struct{ name, old, replacement string }{
		{"top-level null then true", `"invariant":true`, `"invariant":null,"invariant":true`},
		{"escaped equal key", `"invariant":true`, `"invar\u0069ant":false,"invariant":true`},
		{"nested evidence", `"coverage":"none"`, `"coverage":null,"coverage":"none"`},
		{"nested finding", `"published":false`, `"published":true,"published":false`},
		{"nested action", `"kind":"noop"`, `"kind":"publish","kind":"noop"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			payload := strings.Replace(ordinary, tc.old, tc.replacement, 1)
			if payload == ordinary {
				t.Fatal("test anchor missing")
			}
			if _, err := decodeOutcome([]byte(payload)); err == nil || !strings.Contains(err.Error(), "duplicate") {
				t.Fatalf("duplicate accepted or wrong error: %v", err)
			}
		})
	}
	for _, payload := range []string{`[{"x":1,"\u0078":2}]`, strings.Repeat("[", 34) + "0" + strings.Repeat("]", 34), `{"x":1} {"x":2}`, strings.Repeat(" ", maxOutput+1)} {
		if _, err := strictWireShape([]byte(payload)); err == nil {
			t.Fatalf("invalid/overbounded payload accepted")
		}
	}
	if _, err := decodeOutcome([]byte(strings.Replace(ordinary, `"invariant":true`, `"invariant":null`, 1))); err == nil {
		t.Fatal("null scalar accepted")
	}
}
