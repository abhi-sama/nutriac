# ADR 0023: Validate then serialize JSON directly

**Status:** Proposed, measured locally (stacked on ADR 0022).

## Context

json.Dumps previously built a second Go slice/map tree, reboxed every Float
as json.Number, and invoked the general-purpose JSON marshaler on that tree.
This duplicates collection storage and allocation work.

## Decision

Separate validation from emission. The validation pass retains the exact
original source-order traversal, cycle and type checks, logical size budget
and per-value step charge. No program code executes between passes.
Only after validation succeeds, directly append the original values into a
byte buffer; keep a small stack buffer for small values and reserve bounded
capacity for larger values from the validated logical budget.

Sort dictionary keys without mutating their original order. Small dictionaries
use stack key slots; larger ones allocate only a string-key slice. Preserve
the Float marker using strconv and emit stable common escapes directly;
uncommon control characters and invalid UTF-8 delegate to encoding/json,
whose precise escape spelling varies across supported toolchains. Nonfinite
Float failures remain deferred to sorted emission order, preserving the old
precedence over output-size errors. The output-size limit still applies to
the complete serialized document, not just the validated logical size.

## Consequences

On Apple M1 / Go 1.27.4 (five randomized pairs, GOMAXPROCS=1), encoding the
preloaded 3,072-order Sales Report input used 12,293 → 2 allocations,
1,310,828 → 262,144 allocated bytes and median paired 2.99× speedup.
The 10,000-Int input used 20,005 → 2 allocations (6.20×). The Float array
used 40,005 → 4 (4.13×), and escaped text 2,053 → 2 (1.85×).
All outputs and billed steps matched. Go 1.21.13 also improved the paired
timing of every measured workload, with a small allocated-byte increase
for the plain-text list only due to capacity reservation.

A test-only copy of the earlier encoder acts as a differential oracle.
Tests cover every two-byte string, randomized nested values, Unicode,
nonfinite values, cycles, exact output and step limits, malformed keys,
shared collections, and dictionary order. No public API or resource
accounting change.
