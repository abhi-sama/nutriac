# Membership operator pilot (#144)

Base: signed v0.55.0, Apple M1 Go 1.27.4. This is an isolated prototype,
initially held for the size gate. Regular cap subsequently approved at 7.7%;
no rebaseline or new experimental activation.

## Semantics and execution

Reserved `in` and contiguous `!in`; existing range grammar and precedence
are preserved relative to all previous operators. Lists/Tuples use ordered
existing equality with first-match termination; Set/Dict query keys, String
uses existing substring work accounting and ranges use bounded unsigned
distance arithmetic across the full Int64 domain. Both sides evaluated once.
The reference evaluator dispatches membership off the existing hot switch;
accelerated modes fall back. Check infers Bool and rejects known operand
mismatches; effect inspection marks possible failure without introducing I/O.
Fixed-shape arrays have no runtime representation on v0.55.0; membership for
them is deferred until their implementation.

## Five paired samples (150 ms, GOMAXPROCS=1, medians)

| Benchmark | v0.55.0 | Pilot | allocations/op |
|---|---:|---:|---:|
| ParseSalesReport | 46.833 µs | 47.540 µs | 944 → 944 |
| EvalLoopCalls | 190.046 µs | 190.486 µs | 2605 → 2605 |
| RunSalesReport | 192.648 µs | 195.354 µs | 1255 → 1255 |

On 1,000 integer items (same list, matching or missing target), use membership
versus explicit `for x := xs { if n == x { return true } }; return false`.

| Target | Explicit loop | Membership | Speedup |
|---|---:|---:|---:|
| First | 163.3 ns | 86.15 ns | 1.90x |
| Middle | 34.514 µs | 7.165 µs | 4.82x |
| Last | 68.861 µs | 14.198 µs | 4.85x |
| Miss | 68.830 µs | 14.187 µs | 4.85x |

Allocation counts unchanged (one on first-hit, two on middle/last/miss in
the measured complete function call). An initial evaluator switch insertion
caused 28% slowdown in ordinary loop calls; moving membership to a separate
rare dispatch restored the baseline without changing allocations.

## Validation

Default, accelerated, isolated typed-loop, numeric storage and targeted
JS/WASM/WASI test suites passed; checked return contracts, effect reporting,
operand order, integer extrema, first-match behavior, dynamic diagnostics,
lexical boundaries, formatter and repository editor grammar. The browser
extension and website/playground highlighters are separate assets to update
only if the feature graduates. No change to external website or binaries.

The initial signed prototype measured 3,450,606 bytes on regular macOS ARM64,
4,737 bytes above the original 7.5% cap of 3,445,869. All seven other
profiles passed. The explicitly approved 7.7% regular cap is 3,452,280 bytes;
accelerated cap stays 9%, with the same fixed baseline (ADR 0047).
