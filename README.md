<p align="center"><img src="docs/assets/nutria-mascot.png" alt="Nutria mascot" width="88" height="88"></p>
<h1 align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/assets/nutria-wordmark-dark.svg">
    <img src="docs/assets/nutria-wordmark-light.svg" width="154" height="44" alt="Nutria">
  </picture>
</h1>
<p align="center"><strong>Build tools you can reason about.</strong></p>
<p align="center">
  <a href="https://play.nutrialang.org/">Playground</a> ·
  <a href="https://github.com/nutria-lang/nutriac/releases/latest">Download</a> ·
  <a href="https://nutrialang.org/quickstart/">Quickstart</a> ·
  <a href="https://nutrialang.org/">Website</a>
</p>

Nutria is a programming language for command-line tools, CI checks, and state
machines. Write readable logic with explicit errors, test it with reproducible
inputs, and run it with bounded execution.

Nutria pairs Python-style dynamic values with Go-style packages. Start with a
script to clean logs or summarize a report, then use tests, diagnostics, and
the formatter when it becomes a tool your team relies on.

## A small script that does something

This cleans up a pipe-delimited log line without dropping empty fields:

```text
pkg main

import (
    io/text
    collections/list
)

fun Main() {
    let cleaned = []
    for field := text.Split(" WARN |   | request timed out | ", "|") {
        list.Append(cleaned, text.TrimSpace(field))
    }
    Println(text.Join(cleaned, "|"))
}
```

```text
WARN||request timed out|
```

[Run and test the log cleanup example in the Playground](https://play.nutrialang.org/?example=log_cleanup).

## Run it locally

### Homebrew

Install with the [Nutria tap](https://github.com/nutria-lang/homebrew-brew) on macOS or
Linux (ARM64 and x86-64):

```sh
brew install nutria-lang/brew/nutria
nutria --version
```

Homebrew adds the tap automatically. The fully qualified name trusts only the Nutria formula.
Afterward, `brew upgrade nutria` works when the name is unambiguous.

Each command has its own help: `nutria test --help`, `nutria fmt --help`,
`nutria inspect --help`, and `nutria doc --help`. `nutria --version`
(or `nutria -V`) prints the release version. Ordinary local Go builds report
`devel`.

### Standalone download

Download the [latest release](https://github.com/nutria-lang/nutriac/releases/latest)
for macOS or Linux, then unpack it. The archive includes a standalone binary and
the license. Download the source archive separately for the examples.
No Go installation is needed.

From the unpacked directory:

```sh
curl -fL https://github.com/nutria-lang/nutriac/archive/refs/tags/v0.51.0.tar.gz -o source.tar.gz
mkdir -p nutriac-source && tar -xzf source.tar.gz -C nutriac-source --strip-components=1
./nutria nutriac-source/examples/log_cleanup/main.nutria
./nutria test nutriac-source/examples/log_cleanup/main.nutria
```

Or build and test from a repository checkout with Go 1.21 or later:

```sh
go test ./...
go build -o ./nutria ./cmd/nutria
```

### Collection transforms

Since v0.50.0, Nutria provides `list.Map`, `list.Filter`,
`list.ParallelMap`, and `list.ParallelFilter`. Ordinary Map and Filter
remain sequential. Explicit parallel calls use isolated workers when
worthwhile and guarded sequential fallback on WASM or small workloads.
Go embedding and REPL retain their existing restrictions on explicit
parallel requests. See the [collection transforms guide](docs/language/experimental-parallel.md).
The earlier v0.49.0 release required an experimental build tag.

### Experimental executors and specialization (research only)

The source includes a typed intermediate representation for numeric
loops, fused instructions, and dedicated numeric-list and dictionary-key
reductions. These paths remain behind a build tag and private test gate:
ordinary range/list loop execution is unchanged. The shared scalar IR also
supports eligible collection callbacks in standard builds. The typed-loop
build tag alone selects the isolated loop-research profile; the historical
combined tags select the regular collection runtime.
The LLVM comparison requires an external compiler in the test harness only.
See the [experiment and measurements](experiments/typed-loop-ir/README.md)
and [implementation decision](docs/adr/0021-typed-loop-specialization.md).
The fused bytecode VM, optimized hybrid executor, conditional callback
research and direct self-tail calls also remain explicit build experiments.
The regular v0.51.0 release retains the reference evaluator and existing
collection APIs; it does not enable these paths. See the [hybrid executor
decision](docs/adr/0034-hybrid-executor-selection.md) and
[tail-call experiment](docs/adr/0039-direct-self-tail-calls.md).

### Migrate legacy syntax

Nutria v0.49.0 prefers `record`, `fun Type::Method(self)` and `return`.
The prior declaration and return spellings still work. To migrate a project,
preview `nutria fmt --recursive .`, then apply
`nutria fmt --recursive --write .`. The formatter preserves comments, strings
and ordinary identifiers. The new reserved word `return` cannot be used as an
identifier; rename any such existing identifier before formatting.

### Interactive prompt

Run `nutria --repl` to try expressions and session-local functions, enums,
records, and record methods without creating a file. Incomplete input shows a continuation prompt. The REPL
shows bounded value previews as plain text;
explicit `Println` output is unchanged. See the [REPL guide](docs/language/repl.md)
for supported input, terminal controls, and color settings.

## What Nutria does differently

- **Checks without running your code.** Use `nutria check main.nutria` for
  syntax and name diagnostics, or add `--diagnostic-format=json` for tools.
  Add `--tests` to include test bodies. The legacy `nutria --check` flag remains supported.
- **Explicit permissions.** Scripts need runner-granted access to reach the
  network or read named environment variables. The Playground makes no live
  network requests on behalf of scripts.
- **Predictable tests.** Co-located `test` blocks, seeded and exhaustive property tests, and
  declared HTTP fixtures let you reproduce failures without a live service.
- **One formatting style.** `nutria fmt main.nutria` previews the result;
  `nutria fmt --write main.nutria` writes it. The formatter uses four spaces,
  expands dense records and lists, and wraps long parenthesized Boolean chains
  at operators. Short record updates, enums, numeric lists, and flat table
  rows stay compact when short. The formatter preserves authored blank lines, comments, and
  string spelling. Legacy `rec` declarations are formatted as `record`,
  legacy method declarations gain the `fun` introducer, and legacy `ret`
  becomes `return`. Upgrade older pinned Nutria binaries before migrating
  source. The Playground, Zed and Neovim also expose the formatter.

From a project root, `nutria fmt --recursive .` lists the files that would
change. Run `nutria fmt --recursive --write .` to apply those changes. It
walks regular `.nutria` files, skipping hidden entries and symlinks. It
checks up to 4,096 source files and 64 MiB of input and validates the whole
tree before making the first edit. Each file is replaced independently;
an I/O error during writing can leave earlier edits in place.

## Where to go next

The [`datetime` guide](docs/language/datetime.md) covers reproducible
timestamps, explicit instant comparison, and qualified
`datetime.Timestamp` contracts.

| Try | What it shows |
| --- | --- |
| [Job state machine](examples/enum_state_machine) | Use enums and guarded tuple cases to express transitions. |
| [Datetime waiver](examples/datetime_waiver) | Parse named-zone timestamps, compare instants, and replay a CI expiry decision. |
| [Page-size properties](examples/property_testing) | Run every value in a bounded range and test wide integer inputs with a seed. |
| [Sales report](examples/sales_report) | Read JSON, use a local package, and emit a summary you can pipe to another tool. |
| [Depth-first stack](examples/list_stack) | Use `list.Pop` and handle an empty stack with `list.TryPop`. |
| [Deduplicate paths](examples/set_dedup) | Use `set.Add` to keep the first occurrence of each path. |
| [SARIF summary](docs/language/examples/sarif_summary) | Stream findings from a large JSON report on the native CLI. |

Read [Effective Nutria](https://nutrialang.org/effective-nutria/) for idioms,
the [language specification](docs/language/spec.md) for semantics, and the
[runtime reference](docs/language/runtime.md) for library APIs and limits.
Go embedders can [register typed host adapters](docs/language/host-adapters.md)
with per-run function grants.
Use [effect inspection](docs/language/effects.md) to examine possible program effects without running it.
Use [`nutria doc`](docs/language/doc.md) to look up a standard package or function, as text or JSON.
See the [testing guide](docs/language/testing.md), [Zed setup](editors/zed),
[Vim and Neovim setup](editors/vim), or [interactive prompt](docs/language/repl.md)
for your workflow.

Nutria is pre-1.0. See the [releases](https://github.com/nutria-lang/nutriac/releases)
for changes and the [benchmark guide](docs/performance/README.md) for how to measure it.
The [implementation decision records](docs/adr/README.md) preserve algorithm choices,
tradeoffs, experimental results and the reasons behind them.

## License

Nutria-owned code is licensed under the [Apache License, Version 2.0](LICENSE),
including the experimental VM where present. [NOTICE](NOTICE) records copyright
and third-party terms. Versions already distributed under MIT keep those
terms; see the [historical MIT notice](licenses/MIT-historical.txt).
