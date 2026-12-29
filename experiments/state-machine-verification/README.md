# Finite state-machine verification pilot (#125)

An offline experiment, not a language feature or a production review policy.
The review lifecycle is modeled with an ordinary deterministic Nutria function;
Go supplies the explicitly declared finite domains, trusted harness, typed wire
boundary and independent comparison model. No real GitHub, LLM, or publishing
service is called. An action is an observation/proposal, never authority.

## Run and replay

From the repository root (Go 1.21 or newer):

```sh
go run ./experiments/state-machine-verification
go run ./experiments/state-machine-verification -mutations -json > report.json
go run ./experiments/state-machine-verification -engine nutria -mutant stale_evidence -replay report.json
go run ./experiments/state-machine-verification -engine nutria -max-depth 0
```

The default verifies both implementations. `-mutations` expects the baseline and
restored original to pass and each of ten deliberately defective models to
fail with an actual policy/fixture witness (not merely an engine error). A
standalone mutant fails the process; a cutoff also returns nonzero. Use `-engine
nutria -source ./your-local-model.nutria` to verify an explicitly selected
compatible model; the trusted wrapper is unchanged. `-replay` requires the exact
recorded source digest, engine, mutation, inputs and outcomes. The committed
[actual stale-evidence witness](evidence/stale-evidence.json) can be substituted
for `report.json` in the replay command above. The extra-domain
[event admission witness](evidence/event-domain.json) is replayable with
`-mutant event_domain`; only the exact independent boundary fixture may
step outside the declared event alphabet, never an arbitrary report event.

## Scope and trust boundary

`machine.nutria` defines `Step(State, Event) Result`, with successful payload
`(nextState, proposedAction)` and stable recoverable failure codes. An accepted
no-op proposes an explicit empty action; rejected transitions preserve the
input state. The immutable records use two synthetic 40-digit revision IDs, two
finding IDs, finite enums, and booleans. One retained evidence receipt and one
tracked finding (current or stale) are modeled; publishing is idempotent for that
tracked identity, not an unbounded guarantee across history. Distinct verified
fix and human thread resolution facts are intentionally preserved. Closed
states reject all late events; complete current evidence is required for the
hypothetical `Approve` proposal. Partial current evidence can support an
advisory `Publish` proposal. Real readiness includes additional CI/security/
human gates; this finite pilot deliberately does not reproduce the deployed bot.

Admission is explicit for the finite event alphabet. A closed state rejects
first (`terminal`), then invalid revision, missing/unknown required finding ID
or unexpected ID is rejected (`invalid_revision`, `invalid_finding_id`,
`unexpected_finding_id`); only then do stale-revision and policy checks run.
Unknown enum kinds are rejected by the typed wire decoder. A same-finding
replay and a conflicting current finding are distinct, and an idempotent
Publish no-op must satisfy exactly the same current/open finding and evidence
checks as the first Publish. The transition assumes a valid input state;
independent invariants verify it. The finite enumeration plus targeted malformed
payload fixtures is not proof about every possible arbitrary input.

`StateInvariant` and `TransitionInvariant` are ordinary named Nutria functions;
they do not call `Step`. Go independently checks the state domain, event-specific
frame/transition laws and explicit fixtures, so a defect is not merely compared
against another execution of the defective transition. The distinct Go transition
implementation uses the same domains, independent fixtures and BFS. Neither
implementation executes an action. The experiment is library-first: no new
keywords, effect category, verifier syntax, generic callback API or production
binary code. The wire adapter exists because the current embedding API executes
`Main`, rather than exposing a reusable precompiled named-function handle.

```mermaid
flowchart TD
  A[Model source snapshot + trusted wire] --> B[Inspect transitive named effects]
  B -->|Unknown or forbidden| F[Failed verification]
  B -->|Known only local mutation| D[Declared finite states and ordered events]
  D --> E[Run exact acceptance and rejection fixtures]
  E --> G[Deterministic BFS from initial states]
  G --> H[Exhaustive valid states x events]
  H --> I{Invariant, fixture, closure, budget checks}
  I -->|Violation| J[Exact counterexample + snapshot replay]
  I -->|Cutoff| K[Incomplete, never pass]
  I -->|All checked| L[Pass for this finite model only]
```

The host snapshots and inspects the same bytes later executed (SHA-256 of model
and trusted wire); no reopening of source during evaluation. All non-transport
functions must be known/pure, allowing only local mutation; only trusted Main
may read args/write captured stdout. No host modules or capability grants. The
existing effect checker is conservative, not a security sandbox; run only
trusted local code or add OS/process isolation for hostile code. Fatal engine
errors are failures, with a first unreturned case and separate confirmation if
single-case replay reproduces failure. Fatal errors are distinct from stable
Result rejections. Transport validates the full typed wire shape and rejects
ambiguous duplicate decoded JSON keys at every object depth (including escaped
equal keys and null overwritten by a valid value). The strict parser is bounded
by the wire output cap and maximum depth 32.

Dedup is a Go comparable nested value with every field, including revision,
nominal enum kind, evidence, finding and all flags; it is not a phase, caller
selected key, JSON hash or probabilistic equality. Domains are explicit and
successors outside them are violations. FIFO expansion in declared order gives
a shortest reachable counterexample; an unreachable fixture or exhaustive
single-step witness is labeled separately. All valid declared state/event pairs
are also checked, even if not reached from an initial state. Reached closure is
proved only when every successor is already known or explored. Exhausting a
finite depth bound alone does not establish closure.

Default limits: 2,000 reached states, depth 32, 100,000 scheduled transitions,
5,000 batches, 60s per verification. Batches of at most 64 cases, 64KiB input
and 128KiB output; Nutria's ordinary runtime budgets remain active. Scheduled,
executed and checked transitions are separate. `-timeout`, `-max-states`,
`-max-depth`, `-max-transitions`, `-max-batches` may restrict the experiment.
A cap with work remaining is `incomplete`, never a pass. A known violation may
be reported alongside incomplete coverage. Report schema v1 includes full
actual-value witnesses, limits, counts, timings and per-phase digests of the
ordered observed input/outcome stream. Digests compare entire actual traces;
they are not used as state identity.

## Measured evidence (review-hardened model)

Apple M1 arm64, Go 1.27.4, CGO disabled, default Nutria build. Exact same input
order and semantics in both implementations. Domain: 576 valid of 1,000
candidate states, 26 events, 14,976 single-step pairs (2,116 accept/12,860
reject), 512 reachable states, depth 9, 13,312 reachable transitions. These
in-domain counts are unchanged from the original experiment. There are now 27
exact independent fixtures (16 rejects, 11 accepts), including eight new
boundary/idempotence checks, no false rejection, mismatch or unexpected
acceptance. Total 28,315 outcomes per complete run. All actual trace digests
matched, including the ten mutants and restored original. Neither baseline
rejected a valid fixture.

| Deliberate defect | First witness | Reachable steps | Single-step violations | Fixture mismatches |
| --- | --- | ---: | ---: | ---: |
| Accept stale receipt | stale_publish | 4 | 24 | 2 |
| Approve partial coverage | outside_declared_domain | 2 | 38 | 1 |
| Republish duplicate | duplicate_or_unanchored_publish | 4 | 16 | 1 |
| Verify fix falsely resolves thread | outside_declared_domain | 2 | 88 | 1 |
| Resolve thread falsely marks fixed | resolution_changed_fix | 4 | 40 | 1 |
| Accept late terminal event | terminal_accepted | 2 | 2,116 | 3 |
| Reject all transitions | exact fixture | 1 (not BFS) | 0 | 27 |
| Omit finite event-domain admission | outside_declared_domain | 1 (boundary fixture) | 0 | 4 |
| Accept conflicting current finding | conflicting_finding_accepted | 2 | 132 | 1 |
| Accept invalid idempotent Publish | invalid_publish_event | 4 | 352 | 3 |

Both caught all 10/10 defects. Reject-all recorded 27 fixture mismatches with
11 false rejections; invariants alone would have missed it. Domain admission
mutant is invisible to in-domain enumeration by construction, but explicit
boundary fixtures catch it. Direct mutant-outcome tests independently prove
both Go and Nutria invariant predicates reject accepted corruptions for the
three new defects; they are not merely fixture mismatches. Example shortest
witness: partial receipt for revision A, push B, finding on B, publish on B
using the retained stale receipt from A. Replay records exact revisions,
finding identity, states and proposed action, not a reconstructed explanation.

Five one-iteration benchmark samples per engine, `GOMAXPROCS=1 CGO_ENABLED=0`
`go test ./experiments/state-machine-verification -run '^$' -bench '^BenchmarkVerification$' -benchmem -benchtime=1x -count=5`.
Medians, verification only (engine setup excluded; bytes are cumulative
allocated, not peak RSS):

| Full verification | Go | Go + Nutria |
| --- | ---: | ---: |
| Wall time | 101.99 ms | 2,099.77 ms |
| Allocated bytes | 34,507,632 | 1,801,600,672 |
| Allocations | 57,986 | 16,722,625 |
| Actual outcomes | 28,315 | 28,315 |

Go+Nutria is about **20.6x slower**, with about 52.2x cumulative allocated
bytes, in this harness including trace encoding, strict duplicate-key JSON
validation and repeated `nutria.Run` parsing/checking. This is not bare
transition runtime. The original model's 28,307-outcome measurement was
109.81ms / 2,308.36ms with ~44.3x allocated bytes; it preceded the additional
fixtures and strict wire checks, so these are separate workload baselines, not
a speedup claim. The review-hardened baseline in a separate CLI run measured
Go 108.50ms and Nutria 1,583.48ms. The repaired rerun was Go 80.71ms and
Nutria 1,799.74ms (1.58ms Nutria snapshot/setup). These are observed
edit-selection/verification/repair proxies, **not measured human authoring
or repair time**; Go recompilation is not included. Neither language caught
more defects in this matched test. See [raw five samples](evidence/review-fix/verification.txt).

Keep this as an experimental offline correctness tool. The payoff is a policy
source that stays ordinary Nutria, explicit domain evidence and replay; it is
not a performance win or evidence Nutria improves human repair time. Before
considering production use, measure the impact of an existing-API persistent
batch/compiled invocation design, broader actual workflow states/fixtures and
model authoring errors; do not weaken verification or add language features to
hide these costs. No production release-size budget changes.

See [transition cost breakdown](COSTS.md) for the pinned follow-up profiling grid.

The separate [#156 compiled-program experiment](COMPILED-PROGRAM.md) uses the same verified model with named typed inputs/results or matched Main/JSON. The historical #125 cost grid and permanent frozen policy workload remain unchanged. See [stage 1](COMPILED-PROGRAM-STAGE1.md) for checked Main-only evidence.
