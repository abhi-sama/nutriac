package main

// These value-only records are comparable Go values. The exact structural
// State (all nested fields), never a hash or phase, is the BFS identity.
const (
	revA = "1111111111111111111111111111111111111111"
	revB = "2222222222222222222222222222222222222222"
	idA  = "finding-a"
	idB  = "finding-b"
)

// Nominal wire enum kinds mirror the model's Nutria enum contracts; JSON
// carries their scalar labels at fixed typed field positions.
type Phase string
type Coverage string
type FindingStatus string
type EventKind string
type ActionKind string

type Evidence struct {
	Revision string   `json:"revision"`
	Coverage Coverage `json:"coverage"`
}
type Finding struct {
	Revision  string        `json:"revision"`
	ID        string        `json:"id"`
	Status    FindingStatus `json:"status"`
	Published bool          `json:"published"`
	Resolved  bool          `json:"resolved"`
}
type State struct {
	Phase    Phase    `json:"phase"`
	Revision string   `json:"revision"`
	Evidence Evidence `json:"evidence"`
	Finding  Finding  `json:"finding"`
	Approved bool     `json:"approved"`
}
type Event struct {
	Kind     EventKind `json:"kind"`
	Revision string    `json:"revision"`
	ID       string    `json:"id"`
}
type Action struct {
	Kind     ActionKind `json:"kind"`
	Revision string     `json:"revision"`
	ID       string     `json:"id"`
}
type Case struct {
	State State `json:"state"`
	Event Event `json:"event"`
}
type Outcome struct {
	Accepted  bool   `json:"accepted"`
	Code      string `json:"code"`
	Next      State  `json:"next"`
	Action    Action `json:"action"`
	Invariant bool   `json:"invariant"`
}

func initial(rev string) State {
	return State{"open", rev, Evidence{"", "none"}, Finding{Status: "none"}, false}
}
func noop() Action { return Action{Kind: "noop"} }
func accept(s State) Outcome {
	return Outcome{Accepted: true, Next: s, Action: noop(), Invariant: true}
}
func reject(s State, code string) Outcome {
	return Outcome{Code: code, Next: s, Action: noop(), Invariant: true}
}
func proposed(s State, kind, rev, id string) Outcome {
	return Outcome{Accepted: true, Next: s, Action: Action{ActionKind(kind), rev, id}, Invariant: true}
}

// Plain Go reference implementation: ordinary procedural policy, no Nutria
// calls. Mutants are precompiled alternate guard/assignment decisions, not
// post-processing fabricated observations.
func goStep(s State, e Event, mutant string) Outcome {
	if mutant == "reject_all" {
		return reject(s, "reject_all")
	}
	if s.Phase == "closed" && mutant != "terminal" {
		return reject(s, "terminal")
	}
	if code := eventDomainError(e); code != "" && mutant != "event_domain" {
		return reject(s, code)
	}
	next := s
	if e.Kind == "push" {
		if e.Revision != s.Revision {
			next.Revision = e.Revision
			next.Approved = false
		}
		return accept(next)
	}
	if e.Revision != s.Revision {
		return reject(s, "stale_revision")
	}
	f := s.Finding
	same := f.Status != "none" && f.Revision == e.Revision && f.ID == e.ID
	switch e.Kind {
	case "partial_receipt":
		if s.Evidence.Revision == e.Revision && s.Evidence.Coverage == "complete" {
			return reject(s, "coverage_regression")
		}
		next.Evidence = Evidence{e.Revision, "partial"}
		return accept(next)
	case "complete_receipt":
		next.Evidence = Evidence{e.Revision, "complete"}
		return accept(next)
	case "finding":
		if same {
			return accept(s)
		}
		if f.Status != "none" && f.Revision == e.Revision && mutant != "finding_conflict" {
			return reject(s, "finding_conflict")
		}
		next.Finding = Finding{Revision: e.Revision, ID: e.ID, Status: "open"}
		next.Approved = false
		return accept(next)
	case "publish":
		if mutant == "invalid_idempotent_publish" && f.Published {
			return accept(s)
		}
		if !same || f.Status != "open" {
			return reject(s, "no_open_finding")
		}
		if (s.Evidence.Revision != e.Revision && mutant != "stale_evidence") || s.Evidence.Coverage == "none" {
			return reject(s, "stale_evidence")
		}
		if f.Published && mutant != "duplicate_publish" {
			return accept(s)
		}
		next.Finding.Published = true
		return proposed(next, "publish", e.Revision, e.ID)
	case "verify_fix":
		if !same {
			return reject(s, "no_finding")
		}
		next.Finding.Status = "fixed"
		if mutant == "verify_fix" {
			next.Finding.Resolved = true
		}
		return accept(next)
	case "resolve_thread":
		if !same || !f.Published {
			return reject(s, "no_thread")
		}
		next.Finding.Resolved = true
		if mutant == "resolve_thread" {
			next.Finding.Status = "fixed"
		}
		return accept(next)
	case "approve":
		if s.Evidence.Revision != e.Revision || (s.Evidence.Coverage != "complete" && mutant != "coverage") {
			return reject(s, "incomplete_coverage")
		}
		if f.Revision == e.Revision && f.Status == "open" {
			return reject(s, "open_finding")
		}
		if s.Approved {
			return accept(s)
		}
		next.Approved = true
		return proposed(next, "approve", e.Revision, "")
	case "close":
		next.Phase = "closed"
		return accept(next)
	default:
		return reject(s, "unknown_event")
	}
}

func validRevision(r string) bool { return r == revA || r == revB }
func validID(id string) bool      { return id == idA || id == idB }

// Terminal precedence is handled by the transition; this is the finite
// payload domain shared by its admission and the independent invariant.
func eventDomainError(e Event) string {
	if !validRevision(e.Revision) {
		return "invalid_revision"
	}
	switch e.Kind {
	case "finding", "publish", "verify_fix", "resolve_thread":
		if !validID(e.ID) {
			return "invalid_finding_id"
		}
	case "push", "partial_receipt", "complete_receipt", "approve", "close":
		if e.ID != "" {
			return "unexpected_finding_id"
		}
	default:
		return "unknown_event" // unknown enum is rejected by Nutria's wire decoder
	}
	return ""
}

// Independent structural/domain invariants. No invocation of goStep or
// Nutria Step, no expected result calculated by the transition itself.
func validState(s State) bool {
	if (s.Phase != "open" && s.Phase != "closed") || !validRevision(s.Revision) {
		return false
	}
	switch s.Evidence.Coverage {
	case "none":
		if s.Evidence.Revision != "" {
			return false
		}
	case "partial", "complete":
		if !validRevision(s.Evidence.Revision) {
			return false
		}
	default:
		return false
	}
	f := s.Finding
	switch f.Status {
	case "none":
		if f.Revision != "" || f.ID != "" || f.Published || f.Resolved {
			return false
		}
	case "open", "fixed":
		if !validRevision(f.Revision) || !validID(f.ID) || (f.Resolved && !f.Published) {
			return false
		}
	default:
		return false
	}
	return !s.Approved || (s.Evidence.Revision == s.Revision && s.Evidence.Coverage == "complete" && !(f.Revision == s.Revision && f.Status == "open"))
}

func violation(c Case, o Outcome) string {
	s, e, n, a := c.State, c.Event, o.Next, o.Action
	if !validState(s) || !validState(n) {
		return "state_invariant"
	}
	if !o.Accepted {
		if o.Code == "" || n != s || a != noop() {
			return "rejected_transition_mutated"
		}
		return ""
	}
	if o.Code != "" {
		return "accepted_with_error"
	}
	if s.Phase == "closed" {
		return "terminal_accepted"
	}
	if eventDomainError(e) != "" {
		return "outside_event_domain"
	}
	if e.Kind != "push" && e.Revision != s.Revision {
		return "stale_event_accepted"
	}
	switch a.Kind {
	case "publish":
		if e.Kind != "publish" || s.Evidence.Revision != s.Revision || s.Evidence.Coverage == "none" {
			return "stale_publish"
		}
		if s.Finding.Revision != s.Revision || s.Finding.ID != e.ID || s.Finding.Status != "open" || s.Finding.Published {
			return "duplicate_or_unanchored_publish"
		}
		if a.Revision != s.Revision || a.ID != s.Finding.ID {
			return "unanchored_action"
		}
	case "approve":
		if e.Kind != "approve" || s.Evidence.Revision != s.Revision || s.Evidence.Coverage != "complete" || s.Approved || (s.Finding.Revision == s.Revision && s.Finding.Status == "open") {
			return "unsafe_approval"
		}
		if a.Revision != s.Revision || a.ID != "" {
			return "unanchored_action"
		}
	case "noop":
		if a != noop() {
			return "nonempty_noop"
		}
	default:
		return "unknown_action"
	}
	// Independent frame/update laws: accepted events may modify only their
	// permitted fields and propose the corresponding action.
	want := s
	wantAction := noop()
	switch e.Kind {
	case "resolve_thread":
		if s.Finding.Revision != e.Revision || s.Finding.ID != e.ID || !s.Finding.Published {
			return "invalid_resolution"
		}
		want.Finding.Resolved = true
		if n != want || a != wantAction {
			return "resolution_changed_fix"
		}
	case "verify_fix":
		if s.Finding.Revision != e.Revision || s.Finding.ID != e.ID || s.Finding.Status == "none" {
			return "invalid_fix"
		}
		want.Finding.Status = "fixed"
		if n != want || a != wantAction {
			return "fix_changed_resolution"
		}
	case "finding":
		if s.Finding.Status != "none" && s.Finding.Revision == e.Revision {
			if s.Finding.ID != e.ID {
				return "conflicting_finding_accepted"
			}
			if n != s || a != wantAction {
				return "duplicate_finding"
			}
		} else {
			want.Finding = Finding{Revision: e.Revision, ID: e.ID, Status: "open"}
			want.Approved = false
			if n != want || a != wantAction {
				return "finding_update"
			}
		}
	case "publish":
		if s.Finding.Revision != e.Revision || s.Finding.ID != e.ID || s.Finding.Status != "open" {
			return "invalid_publish_event"
		}
		if s.Evidence.Revision != e.Revision || s.Evidence.Coverage == "none" {
			return "stale_publish"
		}
		if s.Finding.Published {
			if n != s || a != wantAction {
				return "duplicate_publish"
			}
		} else {
			want.Finding.Published = true
			wantAction = Action{"publish", e.Revision, e.ID}
			if n != want || a != wantAction {
				return "publish_update"
			}
		}
	case "approve":
		if s.Approved {
			if n != s || a != wantAction {
				return "duplicate_approval"
			}
		} else {
			want.Approved = true
			wantAction = Action{"approve", e.Revision, ""}
			if n != want || a != wantAction {
				return "approve_update"
			}
		}
	case "push":
		if e.Revision != s.Revision {
			want.Revision = e.Revision
			want.Approved = false
		}
		if n != want || a != wantAction {
			return "push_update"
		}
	case "partial_receipt":
		if s.Evidence.Revision == e.Revision && s.Evidence.Coverage == "complete" {
			return "coverage_regression"
		}
		want.Evidence = Evidence{e.Revision, "partial"}
		if n != want || a != wantAction {
			return "receipt_update"
		}
	case "complete_receipt":
		want.Evidence = Evidence{e.Revision, "complete"}
		if n != want || a != wantAction {
			return "receipt_update"
		}
	case "close":
		want.Phase = "closed"
		if n != want || a != wantAction {
			return "close_update"
		}
	default:
		return "unknown_event"
	}
	return ""
}

// Explicit finite field domains; include stale evidence and finding revisions.
// Build only structural record combinations, then report how many fail the
// independent domain invariant before checking every valid state/event pair.
func declaredDomain() ([]State, int, []Event) {
	revisions := []string{revA, revB}
	ids := []string{idA, idB}
	evidences := []Evidence{{"", "none"}}
	findings := []Finding{{Status: "none"}}
	for _, rev := range revisions {
		for _, coverage := range []string{"partial", "complete"} {
			evidences = append(evidences, Evidence{rev, Coverage(coverage)})
		}
		for _, id := range ids {
			for _, status := range []string{"open", "fixed"} {
				for _, flags := range [][2]bool{{false, false}, {true, false}, {true, true}} {
					findings = append(findings, Finding{rev, id, FindingStatus(status), flags[0], flags[1]})
				}
			}
		}
	}
	states := []State{}
	candidates := 0
	for _, phase := range []string{"open", "closed"} {
		for _, rev := range revisions {
			for _, ev := range evidences {
				for _, f := range findings {
					for _, approved := range []bool{false, true} {
						candidates++
						s := State{Phase(phase), rev, ev, f, approved}
						if validState(s) {
							states = append(states, s)
						}
					}
				}
			}
		}
	}
	events := []Event{}
	for _, k := range []string{"push", "partial_receipt", "complete_receipt", "finding", "publish", "verify_fix", "resolve_thread", "approve", "close"} {
		for _, rev := range revisions {
			if k == "finding" || k == "publish" || k == "verify_fix" || k == "resolve_thread" {
				for _, id := range ids {
					events = append(events, Event{EventKind(k), rev, id})
				}
			} else {
				events = append(events, Event{EventKind(k), rev, ""})
			}
		}
	}
	return states, candidates, events
}

type Fixture struct {
	Name     string
	Input    Case
	Expected Outcome
}

// Hand-specified witnesses: exact outcomes, not just generic acceptance.
// In particular reject-all satisfies many safety invariants but fails these.
func stalePublished(s State) State { s.Evidence = Evidence{revB, "partial"}; return s }

func fixtures() []Fixture {
	a := initial(revA)
	partial := a
	partial.Evidence = Evidence{revA, "partial"}
	full := a
	full.Evidence = Evidence{revA, "complete"}
	finding := partial
	finding.Finding = Finding{Revision: revA, ID: idA, Status: "open"}
	published := finding
	published.Finding.Published = true
	resolved := published
	resolved.Finding.Resolved = true
	fixed := published
	fixed.Finding.Status = "fixed"
	fullOpen := resolved
	fullOpen.Evidence = Evidence{revA, "complete"}
	fullFixed := fixed
	fullFixed.Evidence = Evidence{revA, "complete"}
	approved := fullFixed
	approved.Approved = true
	pushed := published
	pushed.Revision = revB
	stale := pushed
	stale.Finding = Finding{Revision: revB, ID: idB, Status: "open"}
	closed := published
	closed.Phase = "closed"
	return []Fixture{
		{"accept_receipt", Case{a, Event{"complete_receipt", revA, ""}}, accept(full)},
		{"reject_stale_receipt", Case{a, Event{"complete_receipt", revB, ""}}, reject(a, "stale_revision")},
		{"reject_incomplete_approval", Case{partial, Event{"approve", revA, ""}}, reject(partial, "incomplete_coverage")},
		{"accept_finding", Case{partial, Event{"finding", revA, idA}}, accept(finding)},
		{"duplicate_finding_noop", Case{finding, Event{"finding", revA, idA}}, accept(finding)},
		{"conflicting_finding", Case{finding, Event{"finding", revA, idB}}, reject(finding, "finding_conflict")},
		{"advisory_partial_publish", Case{finding, Event{"publish", revA, idA}}, proposed(published, "publish", revA, idA)},
		{"duplicate_publish_noop", Case{published, Event{"publish", revA, idA}}, accept(published)},
		{"reject_stale_evidence", Case{stale, Event{"publish", revB, idB}}, reject(stale, "stale_evidence")},
		{"human_resolution_not_fix", Case{published, Event{"resolve_thread", revA, idA}}, accept(resolved)},
		{"verified_fix_not_resolution", Case{published, Event{"verify_fix", revA, idA}}, accept(fixed)},
		{"resolved_open_finding_blocks_approval", Case{fullOpen, Event{"approve", revA, ""}}, reject(fullOpen, "open_finding")},
		{"verified_fix_allows_approval", Case{fullFixed, Event{"approve", revA, ""}}, proposed(approved, "approve", revA, "")},
		{"duplicate_approval_noop", Case{approved, Event{"approve", revA, ""}}, accept(approved)},
		{"push_keeps_stale_receipt", Case{published, Event{"push", revB, ""}}, accept(pushed)},
		{"close", Case{published, Event{"close", revA, ""}}, accept(closed)},
		{"terminal_late_push", Case{closed, Event{"push", revB, ""}}, reject(closed, "terminal")},
		{"terminal_late_fix", Case{closed, Event{"verify_fix", revA, idA}}, reject(closed, "terminal")},
		{"reject_receipt_downgrade", Case{full, Event{"partial_receipt", revA, ""}}, reject(full, "coverage_regression")},
		// Boundary witnesses are separate from the finite in-domain enumeration.
		{"reject_unknown_push_revision", Case{a, Event{"push", "not-a-declared-revision", ""}}, reject(a, "invalid_revision")},
		{"reject_unknown_finding_id", Case{partial, Event{"finding", revA, "finding-outside-domain"}}, reject(partial, "invalid_finding_id")},
		{"reject_empty_finding_id", Case{partial, Event{"finding", revA, ""}}, reject(partial, "invalid_finding_id")},
		{"reject_unexpected_id", Case{a, Event{"push", revB, idA}}, reject(a, "unexpected_finding_id")},
		{"terminal_precedes_domain", Case{closed, Event{"push", "outside", idA}}, reject(closed, "terminal")},
		{"reject_wrong_id_idempotent_publish", Case{published, Event{"publish", revA, idB}}, reject(published, "no_open_finding")},
		{"reject_fixed_idempotent_publish", Case{fixed, Event{"publish", revA, idA}}, reject(fixed, "no_open_finding")},
		{"reject_stale_idempotent_publish", Case{stalePublished(published), Event{"publish", revA, idA}}, reject(stalePublished(published), "stale_evidence")},
	}
}
