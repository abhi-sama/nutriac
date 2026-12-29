//go:build nutria_experimental_prepared_program && !js && !wasip1

package main

import (
	"context"
	"fmt"
	"os"
	"reflect"
	"testing"

	nutria "github.com/nutria-lang/nutriac"
)

// The same validated source snapshot and actual transport as #125. Only
// parse/link lifetime changes. The policy itself and all limits stay intact.
type compiledExperimentEngine struct {
	program *nutria.Program
	hash    string
}

func (p compiledExperimentEngine) Name() string     { return "nutria-compiled-experimental" }
func (p compiledExperimentEngine) Snapshot() string { return p.hash }
func (p compiledExperimentEngine) Run(ctx context.Context, cases []Case) ([]Outcome, error) {
	return runWire(ctx, cases, func(ctx context.Context, opts nutria.RunOptions) error {
		_, err := p.program.Run(ctx, nutria.ProgramRunOptions{Args: opts.Args, Stdout: opts.Stdout})
		return err
	})
}
func compileEngine(ctx context.Context, n *nutriaEngine) (compiledExperimentEngine, error) {
	p, err := nutria.Compile(ctx, nutria.CompileOptions{Source: n.source})
	return compiledExperimentEngine{p, n.hash}, err
}
func sameCompiledReport(t testing.TB, a, b Report) {
	t.Helper()
	a.Engine, b.Engine = "", ""
	a.ElapsedMicros, b.ElapsedMicros = 0, 0
	if !reflect.DeepEqual(a, b) {
		t.Fatalf("compiled verification diverged: %+v vs %+v", a, b)
	}
}
func TestCompiledVerificationParity(t *testing.T) {
	ctx := context.Background()
	n, err := newNutriaEngine(modelSource)
	if err != nil {
		t.Fatal(err)
	}
	p, err := compileEngine(ctx, n)
	if err != nil {
		t.Fatal(err)
	}
	fresh := verify(ctx, n, "", defaultLimits())
	got := verify(ctx, p, "", defaultLimits())
	if fresh.Status != "passed" || got.Status != "passed" {
		t.Fatalf("fresh=%s compiled=%s", fresh.Status, got.Status)
	}
	sameCompiledReport(t, fresh, got)
	t.Logf("exact %d outcomes, %d batches, %d reachable states, %d declared pairs, %d fixtures; fresh %dus, compiled %dus", got.ExecutedTransitions, got.Batches, got.ReachedStates, got.Exhaustive.Checked, got.Fixtures.Checked, fresh.ElapsedMicros, got.ElapsedMicros)
	// Compiled model must retain mutant findings and replay, not just pass a
	// positive control. Compare independent Go traces for every mutant.
	for _, m := range mutations {
		t.Run(m, func(t *testing.T) {
			s, err := mutateNutria(modelSource, m)
			if err != nil {
				t.Fatal(err)
			}
			n, err := newNutriaEngine(s)
			if err != nil {
				t.Fatal(err)
			}
			p, err := compileEngine(ctx, n)
			if err != nil {
				t.Fatal(err)
			}
			r := verify(ctx, p, m, defaultLimits())
			g := verify(ctx, goEngine{m}, m, defaultLimits())
			if r.Status != "failed" || r.Fatal != nil || r.Cutoff != "" || !reflect.DeepEqual(r.TraceDigests, g.TraceDigests) {
				t.Fatal("compiled mutant diverged", m, r.Status, r.Fatal)
			}
			w := firstWitness(r)
			if w == nil {
				t.Fatal("missing witness")
			}
			if err := replay(ctx, p, *w); err != nil {
				t.Fatal(err)
			}
		})
	}
}
func compiledCases(n int) ([]Case, []Outcome) {
	fs := costFixtures() // Same pinned inputs used by the exact billed-step control.
	c := make([]Case, n)
	o := make([]Outcome, n)
	for i := range c {
		f := fs[(i+6)%len(fs)]
		c[i], o[i] = f.Input, f.Expected
	}
	return c, o
}

var compiledSink any

func BenchmarkCompiledWire(b *testing.B) {
	ctx := context.Background()
	n, err := newNutriaEngine(modelSource)
	if err != nil {
		b.Fatal(err)
	}
	p, err := compileEngine(ctx, n)
	if err != nil {
		b.Fatal(err)
	}
	b.Run("PrepareOnly", func(b *testing.B) {
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			q, err := compileEngine(ctx, n)
			if err != nil {
				b.Fatal(err)
			}
			compiledSink = q
		}
	})
	for _, size := range []int{1, 64} {
		c, w := compiledCases(size)
		b.Run(fmt.Sprintf("Batch%d", size), func(b *testing.B) {
			for _, mode := range []string{"Fresh", "ColdCompiled", "WarmCompiled"} {
				b.Run(mode, func(b *testing.B) {
					var got []Outcome
					b.ReportAllocs()
					b.ResetTimer()
					for i := 0; i < b.N; i++ {
						switch mode {
						case "Fresh":
							got, err = n.Run(ctx, c)
						case "ColdCompiled":
							var q compiledExperimentEngine
							q, err = compileEngine(ctx, n)
							if err == nil {
								got, err = q.Run(ctx, c)
							}
						case "WarmCompiled":
							got, err = p.Run(ctx, c)
						}
						if err != nil {
							b.Fatal(err)
						}
					}
					b.StopTimer()
					if !reflect.DeepEqual(got, w) {
						b.Fatal("outcome mismatch")
					}
					compiledSink = got
					b.ReportMetric(float64(size), "transitions/op")
				})
			}
		})
	}
}
func BenchmarkCompiledVerification(b *testing.B) {
	ctx := context.Background()
	n, err := newNutriaEngine(modelSource)
	if err != nil {
		b.Fatal(err)
	}
	p, err := compileEngine(ctx, n)
	if err != nil {
		b.Fatal(err)
	}
	for _, tc := range []struct {
		name   string
		engine Engine
	}{{"Fresh", n}, {"WarmCompiled", p}} {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			var r Report
			for i := 0; i < b.N; i++ {
				r = verify(ctx, tc.engine, "", defaultLimits())
				if r.Status != "passed" {
					b.Fatal(r.Status, r.Fatal)
				}
			}
			b.StopTimer()
			b.ReportMetric(float64(r.ExecutedTransitions), "transitions/op")
			b.ReportMetric(float64(r.Batches), "batches/op")
			compiledSink = r
		})
	}
}

// Separate-process high-water RSS measurement; skipped by ordinary tests.
func TestCompiledProcess(t *testing.T) {
	mode := os.Getenv("NUTRIA_PREPARED_PROCESS")
	if mode == "" {
		t.Skip("process measurement only")
	}
	ctx := context.Background()
	n, err := newNutriaEngine(modelSource)
	if err != nil {
		t.Fatal(err)
	}
	var e Engine = n
	switch mode {
	case "fresh":
	case "compiled":
		p, err := compileEngine(ctx, n)
		if err != nil {
			t.Fatal(err)
		}
		e = p
	default:
		t.Fatal("unknown measurement mode")
	}
	switch os.Getenv("NUTRIA_PREPARED_WORKLOAD") {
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
		t.Fatal("unknown measurement workload")
	}
}
