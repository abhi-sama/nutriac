# Runner details

## Enumerate a small domain

Use signed integer literal ranges, named enums and Bool with `:=`. Inclusive ranges can descend. Half-open ranges ascend. The product must contain 1–256 cases. Enum order follows declarations, Bool visits false then true, and the last parameter changes fastest. Every exhaustive case must reach an assertion, possibly through a helper. A silent early return fails with N5003.

For a product above 256, partition into disjoint smaller tests with explicit coverage accounting. For example, 6 states × 5 events × 10 attempts can use two ranges of five attempts each. Keep impossible combinations deliberate and test their rejection or explain why the generator excludes them.

## Seed or replay

A seeded property takes one `n: Int`. The reference runner tries eight boundary values and 128 generated values. A seed affects only seeded generation. Never mix `:` seeded and `:=` exhaustive inputs in one property. An entirely skipped seeded property fails. Prefer total oracles so each sample contributes.

From the skill directory, run

```sh
nutria test --seed 42 assets/limits/main.nutria
nutria test --match "reservations conserve stock" --replay=4,5 assets/limits/main.nutria
nutria test --match "clamp is bounded and idempotent" --replay=-9223372036854775808 assets/limits/main.nutria
```

Use the runner's exact test name and replay values in declaration order, including qualified variants and lower-case booleans. Replay takes actual inputs. A combination index is insufficient. A seeded assertion failure may also supply a smaller example. Preserve the original and check the reduced case separately. Exhaustive failures do not shrink.

## Isolate effects

Place `.nutria-tests.json` beside the package entry. Match names exactly, including case. Keep fixtures local and regular. Each test receives a fresh copy of its declared data and sources. For example, given two tests named below and a local `orders.json`, use

```json
{
  "fixtures": {"reads orders": ["orders.json"]},
  "http": {
    "handles timeout": {
      "https://example.org/orders": {"timeout": true}
    }
  }
}
```

HTTP fixtures also accept `{"body_file":"response.json"}` instead of a timeout. Use the exact URL including query order. Undeclared requests fail. Avoid live services and host secrets. Use a separate CLI integration run for actual grant enforcement, stdin or exit behavior.

For fatal behavior, place one `// want-error N3001` marker on the offending line, substituting the expected diagnostic. List a unique name and relative entry under `fatal`. Add required files under `files` relative to that entry's directory. The runner checks the process exit, diagnostic code, file and line. Checking the parent with `--tests` validates the manifest, not execution of the negative program.

## CI

Read JSON diagnostic output one record per line. Check the process exit too. The test command uses 0 for passing, 1 for test failure and 2 for invocation or setup problems. Compare property `coverage.attempts` and `coverage.exercised` where present. Preserve replay inputs as strings to keep 64-bit values intact.

Check the matching [testing guide](https://github.com/nutria-lang/nutriac/blob/v0.58.0/docs/language/testing.md) and [diagnostics](https://github.com/nutria-lang/nutriac/blob/v0.58.0/docs/language/diagnostics.md) if the runner differs.
