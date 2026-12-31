# Testing Nutria code

Place a test block alongside ordinary functions:

```nutria
pkg math_checks

import (
    core/test
    math
)

test "absolute value reports overflow" {
    let result = math.TryAbs(-9223372036854775808)
    test.ExpectError(result, "out_of_range")
}
```

Run `nutria test path/to/file.nutria` from any directory. This discovers test
blocks in the entry package in source order, including sibling source files.
A test package need not have a `Main`. Normal runs parse test syntax but never
execute test bodies. Tests in imported packages are not discovered.

Use assertions to decide whether a test passes. A test body may finish
normally or exit early with a bare `return`, but it cannot return a value,
including `false`, `null`, or a Result. An invalid return is diagnosed at
`return` before execution (`N2007`), including in `nutria check`, seeded property
runs, and exact replays. It is a setup error, not a counterexample. Helpers
called by tests can still return values.

`test.Equal(actual, expected)` checks scalar values with no type coercion.
`test.ExpectError(result, code)` compares the stable Result error code. An
assertion mismatch produces `N5001` at the assertion's call site. Run tests
with `--diagnostic-format=json` (before the entry file) for one JSON record
per case, or rerun a single case with `--match "exact test name"`. The suite
exits with status 1 for failed tests and 2 for invalid invocation or setup.

### Compare several values at once

`test.EqualAll(pairs)` checks a List of `(actual, expected)` Tuples.
Each pair follows the rules of `test.Equal`, but a mismatch does not stop the comparison, so one run counts all mismatches and lists the first 100:

```nutria
test "plain text is tokenized and ranked by frequency" {
    let ranked = rankFile("excerpt.txt")
    test.EqualAll([
        (ranked[0]["word"], "of"),
        (ranked[0]["count"], 3),
        (ranked[1]["word"], "was"),
        (ranked[1]["count"], 2),
    ])
}
```

```text
FAIL plain text is tokenized and ranked by frequency
main.nutria:47:18: error[N5001]: 2 of 4 assertions failed
47 |     test.EqualAll([
   |                  ^
[1] Expected "of", got "the"
[4] Expected 2, got 5
```

Pairs are numbered from 1.
With `--diagnostic-format=json`, the numbered lines are strings in the diagnostic's `details` array.
A report lists at most 100 mismatches, followed by how many more there are, and shortens long strings.
The count in the message always covers every pair. Each comparison costs one execution step, regardless of whether it differs; bounded scalar report formatting does not charge extra comparison steps. When two long strings have identical shortened previews, the report identifies the first differing zero-based byte and a UTF-8-safe excerpt if found within the first 4,096 bytes; otherwise it reports the shared-prefix lower bound and both lengths.

The whole List is built before the first comparison, so an error while evaluating any value stops the test as usual.
An empty List, an item that is not a two-item Tuple, or a value that is not a scalar also stops the test with `N5001`, without listing earlier mismatches.

## Check tests without running them

Plain `nutria check` validates test names, parameter syntax and domains, and
rejects value returns.
It does not check the names that tests bind or use, such as a parameter that
hides an import.
Add `--tests` to check those and the rest of each body, without executing it:

```sh
nutria check --tests path/to/file.nutria
```

This applies the ordinary checker rules to every test body in the entry package,
including sibling source files, and reports the results together with those that
plain `check` finds.
It includes every source error that `nutria test` reports before it runs a body,
and can find more, because `nutria test` stops at the first error in each test.
For example, it reports a wrong argument count in a branch that is never taken.

It also checks the setup that `nutria test` does for each test:
`.nutria-tests.json`, the declared fixture files, and loading the package from
its temporary copy.
Setup errors follow the source errors and have the same code, message and
location as in `nutria test`.
A source error outside test bodies can prevent this check, because the tests
cannot be discovered until it is fixed.
At most 100 diagnostics are reported in total.
Assertions, and errors that depend on running the code, still need `nutria test`.
Fatal fixtures are separate programs, so only their manifest entries are checked.

A package that declares tests does not need a `Main` here, just as with
`nutria test`.
The command exits with status 1 if it reports a problem.
`--tests` is only valid with `nutria check` or the legacy `nutria --check` form,
before the entry file, and works with
`--diagnostic-format`, `--color` and `--capabilities`.

## Property tests

In Nutria v0.9.0 and later, give a test one `Int` parameter to check the same rule against many inputs:

```nutria
pkg math_properties

import (
    core/result
    core/test
    math
)

test "absolute value is exact unless it overflows"(n: Int) {
    let magnitude = math.TryAbs(n)
    if n == -9223372036854775808 {
        test.ExpectError(magnitude, "out_of_range")
    } elseif n < 0 {
        test.Equal(result.Value(magnitude), -n)
    } else {
        test.Equal(result.Value(magnitude), n)
    }
}
```

The runner tries eight fixed edge cases first (including both Int bounds
and integers beyond JavaScript's safe integer range), then 128 generated
signed 64-bit integers. Each input gets a fresh runtime and, in the CLI,
a fresh copy of its declared test files. The default seed is 1. Pass
`--seed 42` to sample a different sequence without skipping the edge cases.

Since v0.43.0, you can declare a small exhaustive domain beside the parameter:

```nutria
test "available stock ships up to the limit"(n := 1..100) {
    test.Equal(shippable(100, 100 - n, 100), n)
}
```

This runs all 100 integers, in order and in isolation, until the first failure.
Ranges take signed decimal Int literals with an implicit unit step. Like
`for`, `..` includes both bounds and can count down, while `..<` excludes the
upper bound and only counts up. Empty ranges and ranges over 256 cases are
rejected (`N2011`), never sampled. `--seed` only affects seeded properties.

Finite domains also include named enums (local or exported through an import)
and `Bool` (false, then true). Combine domains by declaring multiple parameters:

```nutria
enum Phase { Idle, Running }
enum Event { Start, Stop }

test "all transitions"(phase := Phase, event := Event, enabled := Bool) {
    let next = Transition(phase, event, enabled)
    test.Equal(next == Phase.Idle || next == Phase.Running, true)
}
```

This example assumes a `Transition` function returning `Phase`. It tests
2 × 2 × 2 = 8 combinations. Enum variants follow declaration order. Integer
ranges, Bool, and enums can be mixed, but seeded and exhaustive parameters
cannot. The rightmost parameter advances fastest. The checker calculates the
product cardinality without evaluating user code; the total must be 1–256.
The runner generates combinations lazily, without storing the entire product.

A property counts as one test. Every exhaustive input must reach `test.Equal`,
`test.EqualAll` or `test.ExpectError`, including through a helper or an import alias, or the
first unexercised case fails with `N5003`. For seeded properties, skipping some
inputs is allowed but skipping all inputs fails. Reports count input cases,
not assertion calls. Ordinary tests are unchanged.

The runner stops a property at the first
failing input, reports the original diagnostic, and prints a replay command.
Replaying runs just that input, without requiring the original seed:

```sh
nutria test --match "absolute value is exact unless it overflows" --replay=-9223372036854775808 examples/numeric_bounds/main.nutria
```

Replay uses actual values, not combination indices. For example:

```sh
nutria test --match "all transitions" --replay=Phase.Running,Event.Stop,true main.nutria
````

Pass one comma-separated value per declared parameter, using the exact qualified
variant spelling (including the import alias for an imported enum). Integer
replay keeps its decimal spelling; booleans use `false` or `true`. Invalid or
out-of-domain values are rejected before any execution. Reordering an enum's
variants does not change what a replay runs. A seeded assertion
mismatch can additionally report a smaller input. The runner makes up to
64 isolated attempts toward zero, accepting only the same kind of mismatch
at the same assertion. For `test.EqualAll`, the first pair that differs must
also be the same. It does not guarantee a global minimum. The original
diagnostic, input, seed, and replay command remain available. Exact replays,
exhaustive runs, and other runtime errors are not shrunk.

In JSON, `property.input` is the exact replay string; single-integer inputs
remain decimal strings. `property.seed` (seeded only) and optional
`property.shrunkInput` remain exact decimal strings. An exhaustive failure or
exact replay has `property.mode` of `"exhaustive"` or `"replay"` with no
`seed`. The `coverage` object reports `mode`, `attempts`, and `exercised`
without counting shrink probes. Setup failures and seeded properties that never reach any assertion have no
counterexample. Exhaustive no-assertion failures identify the exact unexercised input. Ordinary test records are unchanged.

## Declared fixtures and fatal diagnostics

Place an optional `.nutria-tests.json` next to the entry file:

```json
{
  "fixtures": {"reads an order": ["orders.json"]},
  "fatal": [
    {"name": "rejects bad argument", "entry": "fatal/main.nutria"},
    {
      "name": "preserves output when input is invalid",
      "entry": "report/main.nutria",
      "files": ["settings.json"],
      "report": "report.json"
    }
  ]
}
```

Every test gets a fresh temporary directory and runtime state. Ordinary tests
receive the package's source graph and only their declared data files.
Each fatal fixture receives its entry file and the listed files, including any
additional required source files. Fatal file and report paths are relative to
the fixture entry directory. Files must be regular and local, with no symbolic
links. The runner bounds fixture count and size and never launches a shell.

For a fatal fixture, put one inline `// want-error N3001` marker on the source
line meant to fail. The runner starts a new Nutria process and requires exit
status 1 and one diagnostic with that code, file, and line. A timeout or a
different line is a test failure. If a seeded `report` is declared, stdout
is staged and replaces it only on success; the negative test also checks that
the previous report's bytes remain unchanged.

All top-level [examples](../../examples) have co-located tests. CI runs
`nutria test` on each package. The [runner example](../../examples/testing)
exercises all three paths.

## Declared HTTPS responses

Tests cannot make live HTTPS requests. In `.nutria-tests.json`, declare
responses under `http`, keyed by test name and then by the exact URL:

```json
{
  "http": {
    "reads a repository": {
      "https://api.github.com/repos/nutria-lang/nutriac": {
        "body_file": "repo.json"
      }
    },
    "handles a timeout": {
      "https://api.github.com/repos/nutria-lang/nutriac": {
        "timeout": true
      }
    }
  }
}
```

Each declared URL has either a relative `body_file` or `timeout: true`.
A body is parsed by the normal HTTP JSON decoder on each call, so malformed
bytes return `invalid_json`. A timeout returns the normal `timeout` Result
immediately. Repeated calls reuse the same response, and each test sees only
its own URL declarations. Matching is literal, including query order.
An undeclared URL fails at the call site with `N5002`, with query values
omitted from the diagnostic. Missing or unsafe body files are test setup
errors. HTTP body files have the same file size limit as ordinary fixtures;
declare them separately under `fixtures` only if the script also needs to
open them directly.

The CLI and WebAssembly test runner use the same fixtures. Running a script
outside a test does not activate fixtures, and live HTTPS remains unavailable
in the playground. See [the HTTPS example](../../examples/https_json).
