package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"reflect"
	"time"
)

type RunReport struct {
	SetupMicros int64  `json:"setup_micros"`
	Repair      bool   `json:"repair"`
	Report      Report `json:"verification"`
}
type Agreement struct {
	Mutation          string `json:"mutation"`
	Repair            bool   `json:"repair"`
	ActualTracesEqual bool   `json:"actual_traces_equal"`
}
type Suite struct {
	SchemaVersion int `json:"schema_version"`
	// Suite pass means the requested verification or mutation experiment
	// succeeded. It is not a publication or merge authorization.
	Passed     bool        `json:"suite_passed"`
	Runs       []RunReport `json:"runs"`
	Agreements []Agreement `json:"agreements"`
}

func buildEngine(name, source, mutant string) (Engine, error) {
	switch name {
	case "go":
		return goEngine{mutant}, nil
	case "nutria":
		patched, err := mutateNutria(source, mutant)
		if err != nil {
			return nil, err
		}
		return newNutriaEngine(patched)
	default:
		return nil, fmt.Errorf("unknown engine %q", name)
	}
}
func experiment(name, source, mutant string, repair bool, limits Limits, timeout time.Duration) RunReport {
	start := time.Now()
	engine, err := buildEngine(name, source, mutant)
	setup := time.Since(start).Microseconds()
	if err != nil {
		return RunReport{setup, repair, Report{SchemaVersion: 1, Engine: name, Mutation: mutant, Status: "failed", Limits: limits, Fatal: &Fatal{Message: err.Error(), Phase: "source_inspection"}}}
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	return RunReport{setup, repair, verify(ctx, engine, mutant, limits)}
}
func runSuite(names []string, source, mutant string, all bool, limits Limits, timeout time.Duration) Suite {
	suite := Suite{SchemaVersion: 1, Passed: true, Agreements: []Agreement{}}
	selection := []string{mutant}
	if all {
		selection = append([]string{""}, mutations...)
	}
	process := func(m string, repair bool) {
		start := len(suite.Runs)
		for _, name := range names {
			x := experiment(name, source, m, repair, limits, timeout)
			suite.Runs = append(suite.Runs, x)
			r := x.Report
			if all && m != "" {
				if r.Status != "failed" || r.Fatal != nil || r.Cutoff != "" || firstWitness(r) == nil {
					suite.Passed = false
				}
			} else if r.Status != "passed" {
				suite.Passed = false
			}
		}
		if len(names) == 2 {
			a, b := suite.Runs[start].Report, suite.Runs[start+1].Report
			equal := a.TraceDigests != nil && b.TraceDigests != nil && a.Status == b.Status && reflect.DeepEqual(a.TraceDigests, b.TraceDigests)
			suite.Agreements = append(suite.Agreements, Agreement{m, repair, equal})
			if !equal {
				suite.Passed = false
			}
		}
	}
	for _, m := range selection {
		process(m, false)
	}
	// Repair proxy: restore original source/toggle and independently verify
	// again. The Go model is precompiled; setup is selection, not compilation.
	if all {
		process("", true)
		for _, name := range names {
			var base, repair Report
			for _, run := range suite.Runs {
				if run.Report.Engine == name && run.Report.Mutation == "" {
					if run.Repair {
						repair = run.Report
					} else {
						base = run.Report
					}
				}
			}
			if !reflect.DeepEqual(base.TraceDigests, repair.TraceDigests) {
				suite.Passed = false
			}
		}
	}
	return suite
}
func human(w io.Writer, s Suite) {
	for _, run := range s.Runs {
		r := run.Report
		label := r.Mutation
		if label == "" {
			label = "baseline"
		}
		if run.Repair {
			label = "repair"
		}
		fmt.Fprintf(w, "%s / %s: %s (complete=%t)\n", r.Engine, label, r.Status, r.Complete)
		fmt.Fprintf(w, "  %d/%d declared states, %d events; %d single-step pairs (%d accepted, %d rejected), %d violations\n", r.DeclaredStates, r.DeclaredCandidates, r.DeclaredEvents, r.Exhaustive.Checked, r.Exhaustive.Accepted, r.Exhaustive.Rejected, r.Exhaustive.Violations)
		fmt.Fprintf(w, "  %d reached states, depth %d, %d checked transitions; closure=%t\n", r.ReachedStates, r.ReachedDepth, r.Reachability.Checked, r.Reachability.Complete)
		fmt.Fprintf(w, "  %d fixtures; %d/%d expected rejects caught; %d false rejects; %d mismatches\n", r.Fixtures.Checked, r.Fixtures.CorrectRejects, r.Fixtures.ExpectedRejects, r.Fixtures.FalseRejections, r.Fixtures.Mismatches)
		fmt.Fprintf(w, "  setup %s, verify %s, %d actual outcomes across %d batches; snapshot %s\n", time.Duration(run.SetupMicros)*time.Microsecond, time.Duration(r.ElapsedMicros)*time.Microsecond, r.ExecutedTransitions, r.Batches, r.Snapshot)
		if r.Cutoff != "" {
			fmt.Fprintf(w, "  INCOMPLETE: %s\n", r.Cutoff)
		}
		if r.Fatal != nil {
			fmt.Fprintf(w, "  FAILURE: %s: %s\n", r.Fatal.Phase, r.Fatal.Message)
		}
		if x := firstWitness(r); x != nil {
			fmt.Fprintf(w, "  witness %s (%d step(s), shortest reachable=%t):\n", x.Reason, len(x.Trace), x.ShortestReachable)
			data, _ := json.MarshalIndent(x, "  ", "  ")
			fmt.Fprintf(w, "  %s\n", data)
		}
	}
	for _, a := range s.Agreements {
		fmt.Fprintf(w, "Go/Nutria actual traces match [%s repair=%t]: %t\n", a.Mutation, a.Repair, a.ActualTracesEqual)
	}
	fmt.Fprintf(w, "Experiment suite passed: %t. No action was executed or authorized.\n", s.Passed)
}
func replayFile(path, name, source, mutant string, timeout time.Duration) error {
	if name == "both" {
		return fmt.Errorf("select one -engine for replay")
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	d := json.NewDecoder(io.LimitReader(f, 4<<20))
	d.DisallowUnknownFields()
	var s Suite
	if err = d.Decode(&s); err != nil {
		return err
	}
	if s.SchemaVersion != 1 {
		return fmt.Errorf("unsupported report schema")
	}
	if err = d.Decode(new(any)); err != io.EOF {
		return fmt.Errorf("trailing report data")
	}
	for _, run := range s.Runs {
		r := run.Report
		if r.Engine != name || r.Mutation != mutant || run.Repair {
			continue
		}
		if r.SchemaVersion != 1 {
			return fmt.Errorf("unsupported verification schema")
		}
		engine, err := buildEngine(name, source, mutant)
		if err != nil {
			return err
		}
		if engine.Snapshot() != r.Snapshot {
			return fmt.Errorf("source snapshot differs; refuse replay")
		}
		w := firstWitness(r)
		if w == nil {
			return fmt.Errorf("no policy/fixture witness in selected report")
		}
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		if err = replay(ctx, engine, *w); err != nil {
			return err
		}
		fmt.Printf("Reproduced %s at exact snapshot %s (%d steps). No action executed.\n", w.Reason, r.Snapshot, len(w.Trace))
		return nil
	}
	return fmt.Errorf("selected engine/mutation not in report")
}
func main() {
	l := defaultLimits()
	engine := flag.String("engine", "both", "go, nutria or both")
	mutant := flag.String("mutant", "", "deliberate transition defect (see README)")
	all := flag.Bool("mutations", false, "run baseline, deliberate mutations, and repair verification")
	asJSON := flag.Bool("json", false, "versioned JSON report")
	model := flag.String("source", "", "inspect and execute an explicitly selected Nutria model instead of the embedded fixture")
	replayPath := flag.String("replay", "", "suite JSON file containing exact witness")
	timeout := flag.Duration("timeout", 60*time.Second, "wall-time budget per verification")
	flag.IntVar(&l.MaxStates, "max-states", l.MaxStates, "reachable-state cap")
	flag.IntVar(&l.MaxDepth, "max-depth", l.MaxDepth, "maximum discovered depth")
	flag.IntVar(&l.MaxTransitions, "max-transitions", l.MaxTransitions, "total scheduled transition cap")
	flag.IntVar(&l.MaxBatches, "max-batches", l.MaxBatches, "total batch budget")
	flag.Parse()
	fail := func(err error) { fmt.Fprintln(os.Stderr, err); os.Exit(2) }
	if *engine != "both" && *engine != "go" && *engine != "nutria" {
		fail(fmt.Errorf("invalid engine"))
	}
	if *timeout <= 0 || !l.valid() {
		fail(fmt.Errorf("invalid verification limits"))
	}
	if *all && *mutant != "" {
		fail(fmt.Errorf("choose -mutations or -mutant"))
	}
	if *mutant != "" {
		known := false
		for _, m := range mutations {
			if *mutant == m {
				known = true
			}
		}
		if !known {
			fail(fmt.Errorf("unknown mutation %q", *mutant))
		}
	}
	source := modelSource
	if *model != "" {
		f, err := os.Open(*model)
		if err != nil {
			fail(err)
		}
		data, err := io.ReadAll(io.LimitReader(f, 1<<20+1))
		f.Close()
		if err != nil || len(data) > 1<<20 {
			fail(fmt.Errorf("cannot read bounded source snapshot"))
		}
		source = string(data)
	}
	if *replayPath != "" {
		if err := replayFile(*replayPath, *engine, source, *mutant, *timeout); err != nil {
			fail(err)
		}
		return
	}
	names := []string{*engine}
	if *engine == "both" {
		names = []string{"go", "nutria"}
	}
	if *model != "" && *engine != "nutria" {
		fail(fmt.Errorf("-source requires -engine nutria; Go is a fixed reference model"))
	}
	suite := runSuite(names, source, *mutant, *all, l, *timeout)
	if *asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(suite); err != nil {
			fail(err)
		}
	} else {
		human(os.Stdout, suite)
	}
	if !suite.Passed {
		os.Exit(1)
	}
}
