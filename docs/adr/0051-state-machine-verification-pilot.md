# ADR-0051: Offline finite state-machine verification pilot

**Status:** Experimental (#125)

## Decision

Use ordinary, named Nutria transition and invariant functions, immutable typed
state/event/action records and existing Result semantics. Validate the exact
source snapshot and conservative existing effects, then execute under bounded
trusted Go embedding without capabilities. Explicit finite domains and independent
accept/reject fixtures accompany state invariants and event/action transition
laws. Use full structural state identity and deterministic FIFO reachability
exploration, plus exhaustive declared single-step cases. Report closure and
cutoffs separately and preserve exact revision-bound counterexamples for replay.
A proposed action is never authority to execute it.

## Alternatives

Do not add FSM syntax, a generic dynamic callback API, a solver, or host capability
grants before demonstrating value. Do not make a phase-only key or bounded-depth
search masquerade as full coverage, or rely on safety invariants alone (reject-all
can pass them). Keep inspection and evaluation tied to one immutable source
snapshot. The harness is trusted; it is not an OS sandbox.

## Evidence and consequences

The [experiment and reproducible measurements](../../experiments/state-machine-verification/README.md)
compare an independent Go model and Go+Nutria: 576 valid declared states, 26
ordered events, 14,976 exhaustive pairs, 512 reachable states and depth 9.
Both implementations match every trace digest, reject all ten deliberate
mutants with evidence, and check the same 27 exact fixtures without false
rejections. Explicit event domain admission and independent Finding/Publish
invariants cover targeted boundary witnesses; duplicate wire JSON keys are
rejected. In the corrected experiment, Go+Nutria spends about 20.6x more wall
time and 52.2x more cumulative allocation per complete verification than Go.
The original seven-mutant, 19-fixture baseline remains separately documented. This is an
offline proof-of-concept, not a speed improvement, general correctness proof,
production review-policy replacement, or runtime feature graduation. No standard
binary production code or size budget changes.
