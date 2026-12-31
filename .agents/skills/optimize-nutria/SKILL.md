---
name: optimize-nutria
description: Profile, benchmark and optimize Nutria (.nutria) programs. Use for slow loops, collection transforms, JSON or text throughput, excess allocations, step limits, parallel crossover or performance regressions. Focus on the program and its actual runtime.
license: Apache-2.0
compatibility: Nutria regular CLI v0.58.0 or later; confirm installed APIs before use.
---

# Optimize Nutria

1. Pin the target. Identify the binary, flags, host (CLI, Go, REPL, WASI or browser), data size, output contract and budget. Run `nutria --version` and check relevant signatures with `nutria doc --format=json package.Function`. Use matching project docs for a development build. Do not infer guarantees from missing metadata.
2. Preserve the baseline in its own directory with the same sibling files, imports and fixtures. Nutria loads sibling sources automatically. Keep the same step limit, grants and input for both versions. Start with the smallest real reproduction.
3. Test observable behavior before editing. Include empty, singleton, duplicate, invalid and representative large inputs. Check order, first failure, mutation, aliasing, stdout and stderr. For floats preserve evaluation order unless the task defines a tolerance.
4. Identify repeated work and estimate its growth. Read [costs and rewrites](references/costs.md) for concrete replacements and counterexamples. Change one thing at a time. Prefer eliminating a traversal or intermediate result before introducing workers.
5. Run `nutria fmt --write` on edited sources, then `nutria check --tests` and `nutria test` on each entry with tests. Exercise real CLI data paths too. Compare the original and proposed implementations under identical conditions.
6. Report the observed effect, cost paid elsewhere and cases where it may reverse. Keep the simpler version for inconclusive results. If execution is unavailable, describe the hypothesis and commands without claiming a measured gain.

For a filter and map followed by a sum, compare [three implementations](assets/reduction/main.nutria). Run its tests before trying the CLI. The exhaustive check compares the sequential pipeline and the single loop over 225 small input pairs. Main also calls ParallelMap. Small values keep the example free of overflow. For large inputs a fused sum may fail before a later multiplication that the pipeline would have evaluated first.

## Measure a native CLI

From this skill directory run the [comparison script](scripts/compare.py) with Python 3.9+ and a trusted native `nutria` on PATH.

```sh
python3 scripts/compare.py assets/before/main.nutria assets/after/main.nutria --pairs 10
```

The [baseline](assets/before/main.nutria) scans a list repeatedly. The [candidate](assets/after/main.nutria) indexes it once. Both should print 3000. The example assumes Int IDs. Verify that assumption before applying it elsewhere.

- Use separate package paths, `--nutria /path/to/nutria`, optional `--stdin data.json` and repeated `--arg=value`. The helper adds no grants. For permissioned programs use the project harness with identical minimal policies. Run only trusted programs.
- The script checks sources, runs a warm-up pair, then alternates execution order. It rejects failures and byte differences against the first successful run. It captures both streams in memory. Keep outputs small and deterministic, and run assertions separately. Equal output alone cannot prove equivalent side effects.
- Read median milliseconds and median absolute deviation (MAD). A ratio above 1 favors the candidate. Repeat close results and inspect raw samples. Startup, source loading, input, computation and output are included. For hot embedded code time repeated calls inside the actual host and report compilation separately.
- Label peak RSS, allocated bytes and allocation counts separately. The helper measures elapsed time only. Use OS process measurements for peak RSS or an instrumented host for allocations. Step counts measure interpreter work. Never infer memory savings or speed from a lower step count alone.
