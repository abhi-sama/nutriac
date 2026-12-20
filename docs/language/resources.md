# Inspect collection growth

```sh
nutria inspect --resources examples/inspect_resources/main.nutria
nutria inspect --resources --format=json examples/inspect_resources/main.nutria
```

The opt-in resource inspector checks and links source without executing it.
It adds three **cumulative logical growth upper bounds** to the existing
[effect report](effects.md):

- `list_elements`: slots added to Lists, including shallow copies.
- `dict_entries`: entries inserted in Dicts.
- `set_members`: members added to Sets.

The units are not comparable byte costs. Removing a list element never
refunds cumulative growth; replacing an existing list index does not add a
slot. An ordinary indexed dictionary assignment is conservatively charged
as one possible insertion unless the operation necessarily replaces an
existing entry (such as a compound assignment). Set additions and literals
count possible distinct members, even if duplicates reduce actual growth.
Counting starts at function entry, so incoming collections are not charged
for their existing elements. New nested collections are counted when
constructed, but storing an existing reference does not copy its contents.

For the prime sieve, `Sieve(n: Int)` has a list growth bound of
`(abs(n) + 1) + (abs(n - 2) + 1)`: inclusive ranges can descend, so the
formula does not assume a positive input. `Main`, calling `Sieve(30)`,
has a bound of 60 list elements, zero Dict entries and zero Set members.
The actual algorithm adds 41 list elements. Marking composites by index
does not grow them.

The report can infer literal sizes, simple typed integer parameters,
stable input lengths, sums/products, range iterations, nested independent
loops and known calls. Mutations, aliases, reassignments and unresolved
calls conservatively invalidate length proofs; fresh private read-only
collections retain their length. An input length denotes the length at
function entry. Half-open ranges use a nonnegative iteration count;
inclusive ranges with an explicit larger step use a safe unit-step bound.
A condition loop that creates nothing can have zero growth even when its
iteration count is unknown.

Each standard-library export is explicitly classified. New or unresolved
operations default to unknown, not zero. Library operations may use
intrinsic collection-size limits even when the input size is unknown.
For example, `text.Split` creates at most 16,384 elements. JSON item
streams can materialize nested Lists and Dicts during traversal, and
the inspector does not execute or consume them.

The default `nutria inspect` keeps schema version 2 and its original
output. With `--resources`, JSON uses schema version 3 and each summary
includes a `resources` object with three fields. A mathematical integer
formula is a string; an unproven bound is JSON `null`. Text reports
`unknown`. No result is presented as zero merely because analysis is
incomplete. Numeric constants that overflow the internal representation,
excessively large formulas and unsupported dynamic expressions become
unknown where needed. Recursive calls with no possible growth in a
category retain a zero bound: the proof follows known callees, including
native-invoked callbacks, independently of purity or termination.
Other recursive resource categories remain unknown unless a numerical
bound is proven.

This is **not a bound on heap bytes, peak live storage, execution time,
stack usage, or all allocations**. Strings, tuples, records, interpreter
bookkeeping and native implementation temporaries are outside these three
metrics. A zero collection bound does not mean zero memory use. The
inspector does not infer arbitrary loop invariants or termination, and
resource bounds do not grant permissions or enforce an allocation budget.
