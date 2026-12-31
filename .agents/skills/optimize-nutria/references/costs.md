# Cost and equivalence checklist

| Symptom | Candidate rewrite | Confirm first |
| --- | --- | --- |
| Hundreds of probes against the same list | Build `set.FromList(xs)` once, then use `x in seen`. For first occurrences use the Bool returned by `set.Add(seen, x)`. | Both sides must be valid keys (Int, Bool, String). Building eagerly touches items that an early match could skip. Index construction uses time and extra memory. |
| Search for a dictionary key | Use `key in row` or `dict.Get(row, key, fallback)` from `collections/dict`. | An existing null differs from absence. A fallback expression is evaluated before the call. |
| Build a sequence only to check membership | Use `n in 0..<limit` for an ascending integer interval. | Preserve endpoints, direction and step. Inclusive `0..-1` counts down. |
| Filter, transform and sum | Use one accumulator and a direct `for item := xs` loop. | A fused loop interleaves work. Preserve errors, short-circuiting, order and effects. Count only when the resulting collection is unnecessary. |
| Repeated copying | Append to a fresh output list. Move `list.Sorted`, `list.Slice` or `list.Reverse` outside a loop when their input is stable. | These functions return shallow copies. Reusing a copy can introduce aliasing. Record spread also shares nested collections. |
| A new prefix string on every iteration | Accumulate strings with `list.Append`, then `text.Join(parts, "")`. For a large sink, emit bounded chunks if partial output is acceptable. | Compare total size and peak memory. Joining retains parts. Incremental printing changes failure visibility and call count. |
| Repeated parsing | Hoist `regex.Compile(pattern)` or `text.NewReplacer(rules)` out of the loop. Use the Try forms for recoverable input. | Preserve rule order, empty-input behavior and timing of invalid-pattern failures. A replacer performs one pass. |
| Fully loaded input with a tiny summary | Consume `text.TryLines(path)` or native `json.TryStdinItems("rows[]")` once. Consider `text.WordCounts(text.Lines(path), "lower")` for that exact tokenization. | Validate through EOF, including late errors. Aggregates can still grow with distinct inputs. Streaming retains resource limits. |

## Choose a transform

Use `collections/list`. Map returns one item per input. Filter returns the original selected items. Both preserve order and allocate a new outer list. Avoid changing the source while transforming. Use a loop for early exits, multiple accumulators or effectful decisions.

Try `list.ParallelMap` or `list.ParallelFilter` only on eligible targets with substantial independent work. Use a named pure callback and scalar data. Keep captures scalar or a supported compiled pattern. No logging, file I/O or shared mutation. Predicate results must be Bool. Keep Map outputs scalar. The runtime can reject an unproven callback even on an empty list.

Native scripts can use workers. Small or nested calls, browser and WASI can run sequentially with parallel restrictions. REPL and Go embedding reject explicit parallel transforms on the reference build. Sequential Map and Filter remain available. Confirm behavior against the target release.

Measure a loop, sequential transform and eligible parallel form on the same dataset. Vary size, match density and per-item work independently. Count or checksum output during timing only after comparing complete results in correctness tests. Keep the same CPU allocation and runtime settings. Avoid a hard-coded crossover based on a single machine.

## Report a result

Include the binary or revision, build tags, host, input shape, checked outputs, repetitions, spread, elapsed-time boundary, memory metric if measured, and a reproduction command. Report a regression on small inputs even when a large case wins. Do not promise an implementation-specific worker count or speedup.

Consult the matching [runtime](https://github.com/nutria-lang/nutriac/blob/v0.58.0/docs/language/runtime.md), [transform rules](https://github.com/nutria-lang/nutriac/blob/v0.58.0/docs/language/experimental-parallel.md) and [performance notes](https://github.com/nutria-lang/nutriac/tree/v0.58.0/docs/performance) before relying on implementation details.
