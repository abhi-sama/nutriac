package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"hash"
	"time"
)

// Limits are independent from the fixed embedded VM budget per invocation.
// A consumed limit with work remaining is incomplete, never a pass.
type Limits struct {
	MaxStates      int `json:"max_states"`
	MaxDepth       int `json:"max_depth"`
	MaxTransitions int `json:"max_transitions"`
	MaxBatches     int `json:"max_batches"`
}

func defaultLimits() Limits { return Limits{2000, 32, 100000, 5000} }
func (l Limits) valid() bool {
	return l.MaxStates > 0 && l.MaxDepth >= 0 && l.MaxTransitions > 0 && l.MaxBatches > 0
}

type TraceStep struct {
	Input   Case    `json:"input"`
	Outcome Outcome `json:"outcome"`
}
type Witness struct {
	Reason            string      `json:"reason"`
	Initial           State       `json:"initial"`
	Trace             []TraceStep `json:"trace"`
	Expected          *Outcome    `json:"expected,omitempty"`
	ShortestReachable bool        `json:"shortest_reachable"`
}
type Fatal struct {
	Message         string `json:"message"`
	Input           *Case  `json:"first_unreturned_input,omitempty"`
	Phase           string `json:"phase"`
	ReplayConfirmed bool   `json:"replay_confirmed"`
}
type Counts struct {
	Checked    int      `json:"checked"`
	Accepted   int      `json:"accepted"`
	Rejected   int      `json:"rejected"`
	Violations int      `json:"violations"`
	Complete   bool     `json:"complete"`
	First      *Witness `json:"first_witness,omitempty"`
}
type FixtureCounts struct {
	Checked           int      `json:"checked"`
	ExpectedRejects   int      `json:"expected_rejects"`
	CorrectRejects    int      `json:"correct_rejects"`
	FalseRejections   int      `json:"false_rejections"`
	UnexpectedAccepts int      `json:"unexpected_accepts"`
	Mismatches        int      `json:"mismatches"`
	Complete          bool     `json:"complete"`
	First             *Witness `json:"first_witness,omitempty"`
}
type Report struct {
	SchemaVersion        int               `json:"schema_version"`
	Engine               string            `json:"engine"`
	Snapshot             string            `json:"snapshot_sha256"`
	Mutation             string            `json:"mutation"`
	Status               string            `json:"status"`
	Complete             bool              `json:"complete"`
	Cutoff               string            `json:"cutoff,omitempty"`
	Fatal                *Fatal            `json:"fatal,omitempty"`
	Limits               Limits            `json:"limits"`
	DeclaredCandidates   int               `json:"declared_candidates"`
	DeclaredStates       int               `json:"declared_valid_states"`
	DeclaredEvents       int               `json:"declared_events"`
	Fixtures             FixtureCounts     `json:"fixtures"`
	Reachability         Counts            `json:"reachability"`
	Exhaustive           Counts            `json:"exhaustive"`
	ReachedStates        int               `json:"reached_states"`
	ReachedDepth         int               `json:"reached_depth"`
	ScheduledTransitions int               `json:"scheduled_transitions"`
	ExecutedTransitions  int               `json:"executed_transitions"`
	Batches              int               `json:"batches"`
	ElapsedMicros        int64             `json:"elapsed_micros"`
	TraceDigests         map[string]string `json:"trace_digests"`
}

type verifier struct {
	engine Engine
	ctx    context.Context
	report *Report
	hashes map[string]hash.Hash
	domain map[State]bool
}

func (v *verifier) cutoff(reason string) {
	if v.report.Cutoff == "" {
		v.report.Cutoff = reason
	}
}

func (v *verifier) run(phase string, cases []Case, visit func(Case, Outcome) bool) bool {
	r := v.report
	for len(cases) > 0 {
		if v.ctx.Err() != nil {
			v.cutoff("context_budget")
			return false
		}
		if r.Batches >= r.Limits.MaxBatches {
			v.cutoff("batch_budget")
			return false
		}
		remaining := r.Limits.MaxTransitions - r.ScheduledTransitions
		if remaining <= 0 {
			v.cutoff("transition_budget")
			return false
		}
		batch := cases[:min(maxBatch, remaining, len(cases))]
		r.ScheduledTransitions += len(batch)
		r.Batches++
		out, err := v.engine.Run(v.ctx, batch)
		if len(out) > len(batch) {
			err = fmt.Errorf("engine returned extra outcomes")
			out = out[:len(batch)]
		}
		r.ExecutedTransitions += len(out)
		if err == nil && len(out) != len(batch) {
			err = fmt.Errorf("engine returned too few outcomes")
		}
		if err != nil {
			if v.ctx.Err() != nil {
				v.cutoff("context_budget")
				return false
			}
			f := &Fatal{Message: err.Error(), Phase: phase}
			if len(out) < len(batch) {
				x := batch[len(out)]
				f.Input = &x
				// A batch error need not be caused by that case (e.g. a
				// host/batch limit). Only claim exact fatal reproduction
				// when a separately budgeted single-case replay fails.
				if r.ScheduledTransitions < r.Limits.MaxTransitions && r.Batches < r.Limits.MaxBatches {
					r.ScheduledTransitions++
					r.Batches++
					replay, e := v.engine.Run(v.ctx, []Case{x})
					r.ExecutedTransitions += len(replay)
					f.ReplayConfirmed = e != nil && v.ctx.Err() == nil
				}
			}
			r.Fatal = f
		}
		for i, o := range out {
			h := v.hashes[phase]
			if h == nil {
				h = sha256.New()
				v.hashes[phase] = h
			}
			if err := json.NewEncoder(h).Encode(TraceStep{batch[i], o}); err != nil {
				panic(err)
			}
			if !visit(batch[i], o) {
				return false
			}
		}
		if err != nil {
			return false
		}
		cases = cases[len(batch):]
	}
	return true
}
func reason(c Case, o Outcome) string {
	if why := violation(c, o); why != "" {
		return why
	}
	if !o.Invariant {
		return "source_invariant"
	}
	return ""
}
func domainReason(domain map[State]bool, c Case, o Outcome) string {
	if !domain[c.State] || !domain[o.Next] {
		return "outside_declared_domain"
	}
	return reason(c, o)
}
func count(c *Counts, o Outcome) {
	c.Checked++
	if o.Accepted {
		c.Accepted++
	} else {
		c.Rejected++
	}
}

func verify(ctx context.Context, engine Engine, mutant string, limits Limits) Report {
	start := time.Now()
	states, candidates, events := declaredDomain()
	r := Report{SchemaVersion: 1, Engine: engine.Name(), Snapshot: engine.Snapshot(), Mutation: mutant, Limits: limits, DeclaredCandidates: candidates, DeclaredStates: len(states), DeclaredEvents: len(events)}
	if !limits.valid() {
		r.Cutoff = "invalid_limits"
		r.Status = "incomplete"
		return r
	}
	domain := make(map[State]bool, len(states))
	for _, s := range states {
		domain[s] = true
	}
	v := verifier{engine, ctx, &r, make(map[string]hash.Hash), domain}
	// The hand-authored witnesses detect vacuous reject-all behavior.
	fs := fixtures()
	inputs := make([]Case, len(fs))
	for i, f := range fs {
		inputs[i] = f.Input
		if !f.Expected.Accepted {
			r.Fixtures.ExpectedRejects++
		}
	}
	ix := 0
	r.Fixtures.Complete = v.run("fixtures", inputs, func(c Case, o Outcome) bool {
		f := fs[ix]
		ix++
		r.Fixtures.Checked++
		if !f.Expected.Accepted && !o.Accepted {
			r.Fixtures.CorrectRejects++
		}
		if f.Expected.Accepted && !o.Accepted {
			r.Fixtures.FalseRejections++
		}
		if !f.Expected.Accepted && o.Accepted {
			r.Fixtures.UnexpectedAccepts++
		}
		why := domainReason(v.domain, c, o)
		if o != f.Expected || why != "" {
			r.Fixtures.Mismatches++
			if r.Fixtures.First == nil {
				if why == "" {
					why = "fixture:" + f.Name
				}
				want := f.Expected
				r.Fixtures.First = &Witness{Reason: why, Initial: c.State, Trace: []TraceStep{{c, o}}, Expected: &want}
			}
		}
		return true
	})
	if r.Cutoff == "" && r.Fatal == nil {
		v.bfs(events)
	}
	if r.Cutoff == "" && r.Fatal == nil {
		// All declared valid states, not only reachable states. A failure is
		// recorded without pretending that this one-step input is reachable.
		all := make([]Case, 0, len(states)*len(events))
		for _, s := range states {
			for _, e := range events {
				all = append(all, Case{s, e})
			}
		}
		r.Exhaustive.Complete = v.run("single_step", all, func(c Case, o Outcome) bool {
			count(&r.Exhaustive, o)
			if why := domainReason(v.domain, c, o); why != "" {
				r.Exhaustive.Violations++
				if r.Exhaustive.First == nil {
					r.Exhaustive.First = &Witness{Reason: why, Initial: c.State, Trace: []TraceStep{{c, o}}}
				}
			}
			return true
		})
	}
	r.Complete = r.Cutoff == "" && r.Fatal == nil && r.Fixtures.Complete && r.Reachability.Complete && r.Exhaustive.Complete
	if r.Fatal != nil || r.Fixtures.Mismatches > 0 || r.Reachability.Violations > 0 || r.Exhaustive.Violations > 0 {
		r.Status = "failed"
	} else if r.Complete {
		r.Status = "passed"
	} else {
		r.Status = "incomplete"
	}
	r.TraceDigests = make(map[string]string, len(v.hashes))
	for phase, h := range v.hashes {
		r.TraceDigests[phase] = hex.EncodeToString(h.Sum(nil))
	}
	r.ElapsedMicros = time.Since(start).Microseconds()
	return r
}

type node struct {
	state         State
	parent, depth int
	via           TraceStep
}

func traceTo(nodes []node, at int, last TraceStep) Witness {
	path := []TraceStep{last}
	for nodes[at].parent >= 0 {
		path = append(path, nodes[at].via)
		at = nodes[at].parent
	}
	for i, j := 0, len(path)-1; i < j; i, j = i+1, j-1 {
		path[i], path[j] = path[j], path[i]
	}
	return Witness{Initial: nodes[at].state, Trace: path, ShortestReachable: true}
}
func (v *verifier) bfs(events []Event) {
	r := v.report
	// Deterministic order of first discovery: initial revision A then B,
	// FIFO node order, declared event order. Entire comparable values are keys.
	nodes := []node{}
	seen := map[State]int{}
	for _, s := range []State{initial(revA), initial(revB)} {
		if len(nodes) >= r.Limits.MaxStates {
			v.cutoff("state_limit")
			return
		}
		seen[s] = len(nodes)
		nodes = append(nodes, node{state: s, parent: -1})
		r.ReachedStates = len(nodes)
	}
	for i := 0; i < len(nodes); i++ {
		cur := nodes[i]
		inputs := make([]Case, len(events))
		for j, e := range events {
			inputs[j] = Case{cur.state, e}
		}
		complete := v.run("reachability", inputs, func(c Case, o Outcome) bool {
			count(&r.Reachability, o)
			if why := domainReason(v.domain, c, o); why != "" {
				r.Reachability.Violations++
				w := traceTo(nodes, i, TraceStep{c, o})
				w.Reason = why
				r.Reachability.First = &w
				return false
			}
			if _, ok := seen[o.Next]; ok {
				return true
			}
			// At the depth boundary still check already-known successors;
			// only a newly discovered state beyond it makes the proof incomplete.
			if cur.depth >= r.Limits.MaxDepth {
				v.cutoff("depth_limit")
				return false
			}
			if len(nodes) >= r.Limits.MaxStates {
				v.cutoff("state_limit")
				return false
			}
			seen[o.Next] = len(nodes)
			nodes = append(nodes, node{o.Next, i, cur.depth + 1, TraceStep{c, o}})
			r.ReachedStates = len(nodes)
			r.ReachedDepth = max(r.ReachedDepth, cur.depth+1)
			return true
		})
		if !complete {
			return
		}
	}
	r.Reachability.Complete = true
}

// Replay a concrete witness, not a seed or user-supplied state key. The
// caller must validate the report snapshot, engine and mutation first.
func replay(ctx context.Context, engine Engine, w Witness) error {
	state := w.Initial
	states, _, events := declaredDomain()
	domain := make(map[State]bool, len(states))
	for _, s := range states {
		domain[s] = true
	}
	allowed := make(map[Event]bool, len(events))
	for _, e := range events {
		allowed[e] = true
	}
	if !domain[state] {
		return fmt.Errorf("initial replay state outside declared domain")
	}
	if len(w.Trace) == 0 {
		return fmt.Errorf("empty trace")
	}
	// Boundary witnesses may use one explicitly declared malformed event, not
	// arbitrary inputs supplied by the report. Verify the independent fixture
	// expectation before granting this narrow exception to domain replay.
	fixtureReplay := false
	if w.Expected != nil && !w.ShortestReachable && len(w.Trace) == 1 {
		for _, f := range fixtures() {
			if f.Input == w.Trace[0].Input && f.Expected == *w.Expected {
				fixtureReplay = true
				break
			}
		}
	}
	if w.Expected != nil && !fixtureReplay {
		return fmt.Errorf("replay expectation is not a declared fixture")
	}

	for i, step := range w.Trace {
		if step.Input.State != state || !domain[state] || (!allowed[step.Input.Event] && !fixtureReplay) {
			return fmt.Errorf("trace state mismatch at %d", i)
		}
		out, err := engine.Run(ctx, []Case{{state, step.Input.Event}})
		if err != nil {
			return err
		}
		if len(out) != 1 || out[0] != step.Outcome {
			return fmt.Errorf("trace diverged at %d", i)
		}
		state = out[0].Next
	}
	last := w.Trace[len(w.Trace)-1]
	if w.Expected != nil && last.Outcome != *w.Expected {
		return nil
	}
	if why := domainReason(domain, last.Input, last.Outcome); why == "" || why != w.Reason {
		return fmt.Errorf("witness did not reproduce recorded violation")
	}
	return nil
}
func firstWitness(r Report) *Witness {
	if r.Reachability.First != nil {
		return r.Reachability.First
	}
	if r.Fixtures.First != nil {
		return r.Fixtures.First
	}
	return r.Exhaustive.First
}
