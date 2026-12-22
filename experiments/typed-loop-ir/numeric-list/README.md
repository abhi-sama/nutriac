# Read-only numeric list specialization

Stacked on signed readiness head 79945ce. The ordinary interpreter still
runs by default. This experimental slice extends single-binding list loops
over homogeneous Int or finite Float values with scalar-only bodies.
No list representation, language syntax, capability or LLVM changes.
Indexed two-binding traversal, effectful/mutating bodies, nonnumeric/mixed
lists, cancellable execution and parallel accounting remain interpreted.

## Guard and execution

1. Evaluate the original iterable as usual; bypass short lists, native
   test callback and unsupported modes. A nonnumeric first element is
   a dynamic rejection, not a permanent AST rejection.
2. Reuse the same structural cache and bounded positive plan cache from
   #65, adding the iterator's scalar kind to the type guard. Range Int
   and list Int can reuse a plan; Float lists use their own shape.
3. Check homogeneity with a zero-copy, non-allocating pass limited by the
   remaining logical step budget (at least one step per iteration).
   Never retain homogeneity metadata across invocations of mutable Lists.
4. Execute fused bytecode in a separate list driver using the original
   list's boxed values, unboxed registers, checked arithmetic, and per
   element defense-in-depth guards. Increment/decrement the original
   iterator count without allowing mutation. On failure discard all
   speculative locals and billed steps; replay the standard interpreter.
5. Commit scalar locals and exact logical steps only on success.

An initial shared dispatcher regressed scalar integer ranges 23% in rotated
paired timings, even after removing the extra mode branch. This is why the
original range executor is restored byte-for-byte; the separate list driver
reuses the existing fused instruction stream and checked arithmetic helper.
Seven subsequent alternating comparisons against #65 give median time
ratios 0.99951 (integer sum), 0.99760 (branch), 0.99921 (float).
Raw rejected and final comparisons are retained.

## Before this run vs newly added

Apple M1, Go 1.27.4, CGO_ENABLED=0, median of three 180 ms samples. The
existing compound_assignment total() source is unchanged; only the supplied
list size differs. This is loaded function execution, not CLI startup.

| Workload | Before interpreter | New cold | New warm | Steps |
|---|---:|---:|---:|---:|
| Int total, 32 | 1.958 us | 1.956 us | 1.954 us | 134 |
| Int total, 64 | 3.948 us | 1.555 us | 0.477 us | 262 |
| Int total, 20k | 1,230.944 us | 87.304 us | 86.627 us | 80,006 |
| Float total, 20k (derived same reduction) | 1,325.633 us | 147.242 us | 145.956 us | 80,006 |

20k Int list total: 14.21x warm improvement; allocations 19,979 to 2,
bytes 159,952 to 136. Float reduction: 9.08x warm; 20,000 to 2 allocations.
At 32 elements no planning happens; at 64 cold and warm paths win.
A late mixed-type item in an otherwise numeric 20k list, whose body simply
counts elements, has 0 hits and identical output/steps/allocations:
1,305.585 us interpreter vs 1,322.890 us gated (+1.33%). The preflight
avoids speculative arithmetic replay in this common incompatible case.

## Representative application boundary

The existing-example harness from local benchmark-only commit 7ea67cd was
rerun against the final code without adding it to this implementation PR.
All 12 outputs and budgets matched prior execution. The unchanged
compound_assignment total() on 20k inputs is now the positive case.

| Loaded example | Before | New gated warm | Hits/run |
|---|---:|---:|---:|
| Numeric list sum, 20k | 1,249.531 us | 84.916 us | 1 |
| Sales Report, 3 orders | 39.549 us | 39.416 us | 0 |
| Sales Report, 3,072 orders | 1,971.267 us | 1,970.669 us | 0 |

Previous identical list workload in the external reference used ordinary
Python (288.858 us) and native Go (8.068 us). Current native Go ref 8.068 us.
That makes the new Nutria path roughly 3.4x faster than the Python reference
and 10.5x slower than native Go, with exact step-budget accounting. This is
not a language-wide performance claim.

The 1,024-copy Sales Report fixture uses the original three orders and yields
2,046,976 cents. The original record lookup body is outside the numeric list
subset, so no application acceleration claim applies. A separate reduction
comparison uses preloaded input and the same expected total:

| 3,072 orders, same output | Before | New gated warm | Hits/run |
|---|---:|---:|---:|
| Original Total(orders) | 383.136 us | 383.130 us | 0 |
| Pre-extracted list reduction | 190.437 us | 13.310 us | 1 |
| Extraction + reduction (derived) | 642.596 us | 453.011 us | 1 |

The extraction-plus-reduction path improves its own baseline but is still
slower than the original direct record reduction; do not take credit for
a Sales Report speedup.

Normalized stripped opt-in darwin/arm64: 7,953,730 to 7,953,874 raw bytes
(+144), gzip 3,328,123 to 3,330,312 (+2,189). Not a release-archive size gate.

## Reproduce

```sh
CGO_ENABLED=0 go test -tags nutria_experimental_typed_loop ./compiler -run '^TestTyped(NumericList|Loop)' -count=1
CGO_ENABLED=0 go test -tags nutria_experimental_typed_loop ./compiler -run '^$' -bench '^BenchmarkTypedNumericList$|^BenchmarkTypedNumericFloatList$|^BenchmarkTypedNumericListMixedLate$|^BenchmarkTypedNumericListSalesReduction$' -benchmem -benchtime=180ms -count=3
```

Semantic tests cover mixed late elements and mutable aliases across runs,
Int/Float and iterator-kind cache reuse, actual threshold edge, exact budget
and arithmetic failure ordering, mutation rejection, indexed fallback,
cancellation and overflow. Default and pure-Go tagged full suites, vet,
native/Go race, and minimum Go 1.21 tests passed. Numeric list support remains
experimental; broader application coverage is still required before default
enablement.
