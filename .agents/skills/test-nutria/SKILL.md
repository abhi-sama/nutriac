---
name: test-nutria
description: Design, run and debug tests for Nutria .nutria packages. Use for example tests, deterministic properties, exhaustive enum or range coverage, regression cases, exact replay, .nutria-tests.json fixtures, fatal diagnostics and test commands in CI.
license: Apache-2.0
compatibility: Nutria regular CLI v0.58.0 or later; confirm installed APIs before use.
---

# Test Nutria behavior

Start from the public behavior and the smallest counterexample. Identify the target CLI with `nutria --version` and `nutria test --help`. Resolve unfamiliar assertions with `nutria doc --format=json test.Function`. A missing descriptor is unknown, not a successful check. Put tests alongside code in the same package, with `import core/test` in the file that uses it. A test-only package needs no Main. The runner discovers sibling sources but skips imported packages. Test those separately.

## Choose the smallest convincing check

| Question | Technique |
| --- | --- |
| What concrete result should a user see? | Ordinary `test "name" { ... }` with `test.Equal(actual, expected)` for scalars. For several independent scalar checks use `test.EqualAll([(actual, expected), ...])`. |
| Does an operation reject a recoverable input? | `test.ExpectError(attempt, "stable_code")`. For success assert `result.Ok(attempt)` before inspecting its value. |
| Does every finite transition work? | Declare `(state := State, event := Event)` on a test. Count the product in advance. Check next state, acceptance and preserved fields against independent expectations. |
| Is a numeric invariant robust across Int extremes? | Declare one `(n: Int)` seeded property. Include the signed minimum in the design of the oracle. |
| Should execution terminate with a diagnostic? | Use a separate fatal program and a manifest. See [fixtures and replay](references/runner.md). |

Prefer a boundary table or a simpler independent model to rewriting the implementation inside the test. Pair broad properties with anchored examples. For collections check lengths, order, members and mutation separately. Avoid indexed assertions before proving the index exists. Every expression in EqualAll is evaluated before the comparison begins.

## Run and repair

```sh
nutria check --tests main.nutria
nutria test main.nutria
nutria test --diagnostic-format=json main.nutria
```

Plain check skips most test-body analysis. A successful check still requires execution. A test must use assertions, never `return false` or a returned Result. Use assertions on every path through exhaustive properties. Preserve the first failing command, shrink to a stable regression when possible, fix the code and rerun both the replay and the full suite.

Consult [the complete sample](assets/limits/main.nutria) and [its manifest](assets/limits/.nutria-tests.json). Run `nutria test assets/limits/main.nutria` from this skill directory. Expect four tests including a [deliberate contract failure](assets/limits/wrong-kind/main.nutria) isolated by the runner. Report test totals separately from generated input counts. State if any cases were skipped or unavailable.
