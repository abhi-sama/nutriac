# ADR 0030: Allocate Filter results to the number of matches

**Status:** Accepted (v0.50.0, PR #89); graduated from the earlier experimental profile. The historical experiment decisions below are preserved; see [ADR 0032](0032-graduate-collection-transforms.md) for current activation.

**Source:** [Issue #77](https://github.com/nutria-lang/nutriac/issues/77), following [PR #78](https://github.com/nutria-lang/nutriac/pull/78).

## Context

The earlier sequential, interpreted parallel, and typed Filter paths
allocate an interface slot for every source item. Clearing or reslicing
that allocation removes references, but the result still holds its full
backing array. A sparse filter of a large list therefore retains memory
proportional to input size instead of output size.

## Decision

Use a byte-sized Bool mask indexed by the source position and count
successful predicates during the original invocation. Parallel workers
own disjoint index ranges and maintain local counts; no atomic updates to
individual mask entries or global match counter are needed. Once every
callback succeeds, the owner allocates exactly the number of output slots
and copies selected source items in their original order. For an all-match
result, copy the entire source; for no matches, allocate no backing slots.

The mask is temporary and never attached to the result. The source remains
read-only throughout the transform. Each predicate runs once on success;
failure follows the existing sequential replay rules and precise logical
step accounting. The result does not alias the source backing array.
Map still writes directly to its output slots; no API or activation changes.

For N source items and K matches, the temporary predicate storage is O(N)
bytes and the returned backing is O(K) interface slots. Workers contribute
O(W) counters. The final stable copy is O(N) for partial selection and O(K)
for all/none. With 100% selectivity, the temporary mask adds N bytes relative
to the old full-size output allocation.

## Evidence

Apple M1, Go 1.27.4, four scheduler cores and four workers, five alternating
pairs against PR #78 head 95d4b3f; 65,536 Ints, a positive-number predicate
and the default 1M-step limit (393,216 charged steps per transform).
Values were preloaded; the effect proof warmed; plan lowering and allocation
included in timing. Individual median wall times, microseconds:

| Selected | Ordinary sequential before / after | Ordinary parallel before / after | Typed sequential before / after | Typed parallel before / after | Returned backing before / after (bytes) |
| --- | ---: | ---: | ---: | ---: | ---: |
| 0% | 8309 / 7844 | 3248 / 2892 | 974 / 548 | 823 / 418 | 1,048,576 / 0 |
| ~1% | 8249 / 7903 | 3396 / 2947 | 946 / 584 | 841 / 453 | 1,048,576 / 10,496 |
| ~50% | 8480 / 8116 | 3331 / 3118 | 998 / 741 | 849 / 644 | 1,048,576 / 524,576 |
| 100% | 8555 / 8245 | 3597 / 3282 | 1012 / 918 | 872 / 829 | 1,048,576 / 1,048,576 |

Backing bytes estimate capacity times interface-slot width (16 on ARM64),
not a live heap profile. Typed parallel B/op at ~1% was 1,050,542 before
and 78,592 after; at 100% it was 1,050,543 before and 1,116,291 after.
A 2,048-item sweep also improved timing in all four paths; the actual
selectivity changes slightly due to periodic sample construction.
This does not establish a portable worker crossover threshold.

Map control: a focused seven-pair retest of 20,000 Int squares confirmed
typed parallel Map did not regress (338.4 → 324.5 microseconds, median
paired 1.04×). The default, parallel-only and combined conformance suites,
combined vet and targeted race checks passed. Four default release size
gates passed without changing limits; Darwin ARM64 measured 3,396,947
compressed bytes against its 3,397,787-byte limit. The two-tag ARM64 raw
binary grew by 96 bytes and deterministic gzip -9 by 1,040 bytes
(uncommitted build, not a release-size claim).

## Alternatives

- Trimming capacity with a full slice expression retains the entire array.
- Copying compacted results afterward saves retained memory but still stages
  N interface slots and temporarily needs both arrays.
- Reevaluate predicates to count before allocating: violates once-per-item
  callback semantics and adds computation.
- Packed bitset: reduces mask bytes further but complicates independently
  written ranges and requires measured benefits. Keep the byte mask first.

## References

- [ADR 0011](0011-deterministic-data-parallelism.md)
- [ADR 0029](0029-typed-parallel-kernels.md)
- `compiler/list_parallel.go`, `compiler/typed_transform.go`,
  `compiler/filter_memory_test.go`
- Raw paired benchmark evidence remains separate from implementation.
