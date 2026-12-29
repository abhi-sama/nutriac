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
restored original to pass and each of seven deliberately defective models to
fail with an actual policy/fixture witness (not merely an engine error). A
standalone mutant fails the process; a cutoff also returns nonzero. Use `-engine
nutria -source ./your-local-model.nutria` to verify an explicitly selected
compatible model; the trusted wrapper is unchanged. `-replay` requires the exact
recorded source digest, engine, mutation, inputs and outcomes. The committed
[actual stale-evidence witness](evidence/stale-evidence.json) can be substituted
for `report.json` in the replay command above.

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
Result rejections. Transport validates the full typed wire shape.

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

## Measured evidence

Pinned base `e7cb250de58a14fdf26a0c3563f54996a279c329`; Apple M1 arm64,
Go 1.27.4, CGO disabled, default Nutria build. Exact same input order and
semantics in both implementations. Domain: 576 valid of 1,000 candidate states,
26 events, 14,976 single-step pairs (2,116 accept/12,860 reject); 512 reachable
states, depth 9, 13,312 reachable transitions; 19 exact fixtures (8 rejects,
11 accepts), no false rejection, mismatch or unexpected acceptance. Total
28,307 outcomes per complete run. All actual trace digests matched, including
mutants and repaired original. Neither baseline rejected a valid fixture.

| Deliberate defect | First witness | Reachable steps | Single-step violations |
| --- | --- | ---: | ---: |
| Accept stale receipt | stale_publish | 4 | 8 |
| Approve partial coverage | outside_declared_domain | 2 | 38 |
| Republish duplicate | duplicate_or_unanchored_publish | 4 | 16 |
| Verify fix falsely resolves thread | outside_declared_domain | 2 | 88 |
| Resolve thread falsely marks fixed | resolution_changed_fix | 4 | 40 |
| Accept late terminal event | terminal_accepted | 2 | 2,116 |
| Reject all transitions | exact fixture | 1 (not BFS) | 0 |

Both found all 7/7 defects. Reject-all recorded 19 fixture mismatches including
11 false rejections; invariants alone would have missed it. Example shortest
witness: partial receipt for revision A, push B, finding on B, publish on B
using the retained stale receipt from A. The replay records exact revisions,
finding identity, states and proposed action, not a reconstructed explanation.

Five one-iteration benchmark samples per engine, `GOMAXPROCS=1 CGO_ENABLED=0`
`go test ./experiments/state-machine-verification -run '^$' -bench '^BenchmarkVerification$' -benchmem -benchtime=1x -count=5`.
Medians, verification only (engine setup excluded; bytes are cumulative
allocated, not peak RSS):

| Full verification | Go | Go + Nutria |
| --- | ---: | ---: |
| Wall time | 109.81 ms | 2,308.36 ms |
| Allocated bytes | 34,487,288 | 1,529,475,464 |
| Allocations | 57,972 | 16,006,311 |
| Actual outcomes | 28,307 | 28,307 |

Go+Nutria is **21.0x slower** with ~44.3x more cumulative allocated bytes in
this harness. This is the whole verification loop including trace encoding,
typed JSON round-trip and repeated `nutria.Run` parsing/checking, not a claim
about the cost of a bare Nutria transition. A separate normal CLI run measured
Go 112 ms, Nutria 1,642 ms. Mutant source patch+inspection setup for Nutria
1.4–2.2 ms (Go precompiled toggle <1ms); verification 740–851 ms (Go 40–47ms).
Restoring original and rerunning cost Nutria 1.6ms setup +1,653ms verification,
Go <1ms +76ms. These are automated edit-selection/verification and repair
proxies, **not measured human authoring or repair time**; Go recompilation is
not included. Neither language caught more defects in this matched test.

Keep this as an experimental offline correctness tool. The payoff is a policy
source that stays ordinary Nutria, explicit domain evidence and replay; it is
not a performance win or evidence Nutria improves human repair time. Before
considering production use, measure the impact of an existing-API persistent
batch/compiled invocation design, broader actual workflow states/fixtures and
model authoring errors; do not weaken verification or add language features to
hide these costs. No production release-size budget changes.

See [transition cost breakdown](COSTS.md) for the pinned follow-up profiling grid.
