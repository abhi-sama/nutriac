---
name: write-nutria
description: Write, port, refactor or review idiomatic Nutria language code in .nutria files. Use for CLI tools, state machines, records, enums, functions, collection processing and Nutria syntax or checker errors. Preserve semantics and favor simple, efficient code.
license: Apache-2.0
compatibility: Nutria regular CLI v0.58.0 or later; confirm installed APIs before use.
---

# Write idiomatic Nutria

## Establish the target

Read the entry file, sibling sources, tests and project conventions. Identify the target runtime and pinned version. Run `nutria --version`, `nutria --help` and `nutria doc --format=json package.Function` for unfamiliar operations. A local build can report `devel`. Check its revision or build configuration. Use [language patterns](references/language.md) when translating from another language or resolving a checker error.

Default to ordinary Nutria syntax and standard libraries. This skill targets the ordinary release; do not introduce source-only APIs or syntax. Never guess an API spelling from Go, Python or JavaScript. Treat absent descriptor information as unknown: installed signatures and runtime checks, not model memory, are authoritative.

## Implement

1. Put orchestration in `pkg main` with `fun Main()`. Keep parsing, host access and output at the edges. Give domain helpers small inputs, meaningful names and explicit contracts at useful boundaries. Export only intended functions. Use a bare `return` for normal early completion of Main and `cli.Fail(message)` for failure.
2. Represent a fixed shape with a record, a closed choice with an enum and a dynamic mapping with a Dict. Use a tuple when the caller immediately unpacks a small result such as `(next, accepted)`. Use a Result when failure needs a code and message.
3. For a transition, match a typed enum exhaustively or match a tuple of state and event with a deliberate fallback. Put guards before broader cases. Return the new record, leave the input unchanged and test rejection as well as success. See [gate example](assets/gate/main.nutria).
4. For a reduction, prefer one direct loop with a local accumulator. Use a list transform when its entire output is needed. Pick the data structure that answers the question. See [label tally](assets/tally/main.nutria) for one-pass counting with a missing-key default.
5. Use a Try operation for recoverable failures. Match both arms, return a failure or handle it at the boundary. Preserve error codes. Avoid treating a successful null as failure. Keep permission and resource failures visible.
6. Keep the code readable after formatting. Use early exits for exceptional cases, explicit `return`, four spaces and one purpose per helper. Avoid extra abstractions and comments that restate syntax.

## Verify

Run these from the project, substituting the real entry. Format only files within the edit scope. Skip the test command for packages without tests and add a focused test when practical.

```sh
nutria fmt --write main.nutria
nutria check --tests main.nutria
nutria test main.nutria
nutria inspect --format=json main.nutria
```

For a review, preview formatting without `--write`. On older CLIs try `nutria --check --tests main.nutria` if supported. Run the changed behavior with representative input and only the required grants. State what passed, what could not run and what depends on the build. For performance claims compare the same workload and outputs before and after.
