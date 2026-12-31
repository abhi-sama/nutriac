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

<p align="center">
  <a href="https://github.com/nutria-lang/nutriac/releases/latest"><img src="https://img.shields.io/github/v/release/nutria-lang/nutriac" alt="Latest release"></a>
  <a href="https://github.com/nutria-lang/nutriac/actions/workflows/nutria.yml"><img src="https://github.com/nutria-lang/nutriac/actions/workflows/nutria.yml/badge.svg?branch=main" alt="Conformance CI"></a>
  <a href="https://github.com/nutria-lang/nutriac/releases/latest"><img src="https://img.shields.io/badge/platforms-macOS%20%7C%20Linux-blue" alt="macOS and Linux, ARM64 and x86-64"></a>
</p>

Nutria is a readable, dynamic programming language for humans and AI agents
building automation, command-line tools, CI checks and state machines.
Its design makes logic easier to inspect, test and run within explicit limits.

## Why Nutria?

- **Readable logic.** Familiar syntax, Go-style packages, optional contracts,
  records, enums and explicit Results.
- **Verifiable behavior.** Check code before execution, inspect possible
  effects, and use co-located tests with seeded or exhaustive inputs.
  Structured diagnostics give humans and tools precise locations and codes.
- **Controlled execution.** Execution budgets and explicit runtime grants
  keep authority with the runner. Go applications can expose only the typed
  operations a script is allowed to request.

For AI-generated scripts, the workflow is the same as for human-written
code: write, check, test, inspect, then execute with the permissions the
runner chooses. Execution budgets and grants are not a replacement for
process isolation when running untrusted code.

## A state machine you can test exhaustively

This small [example](examples/exhaustive_domains) checks every combination of
two states, two events and a Boolean enable flag: eight independent cases.

![Animated syntax-highlighted Nutria program: declare the package, import tests, define Main, enums, transitions, and exhaustive tests, then run and verify all eight inputs.](docs/assets/nutria-live-coding.gif)

<details>
<summary>View and copy the complete Nutria example</summary>

```text
pkg main // Executable programs use package main.

import core/test // Import the standard test package.

// Enums name the possible states and events.
enum Phase { Idle, Running }
enum Event { Start, Stop }

// fun declares a function; types on parameters and the result are optional contracts.
fun Transition(phase: Phase, event: Event, enabled: Bool) Phase {
    // A disabled transition leaves the current state unchanged.
    if !enabled {
        return phase
    }
    // An arrow case runs one statement when its pattern matches.
    match event {
        case Event.Start -> return Phase.Running
        case Event.Stop -> return Phase.Idle
    }
}

fun Main() { // Main is the program entry point.
    Println(Transition(Phase.Idle, Event.Start, true))
}

// test defines a test; := on each parameter enumerates its whole domain.
test "all transitions"(
    phase := Phase,
    event := Event,
    enabled := Bool
) {
    let next = Transition(phase, event, enabled) // let introduces a local binding.
    // Every combination must reach an assertion: Equal(actual, expected).
    if !enabled {
        test.Equal(next == phase, true)
        return
    }
    test.Equal(next == Phase.Running, event == Event.Start)
}
```

</details>

The program prints `Phase.Running`. The test checks all eight combinations,
including that a disabled transition leaves its state unchanged.
Explore the language in the [browser Playground](https://play.nutrialang.org/).

## Get started

Install the standalone executable on macOS or Linux (ARM64 or x86-64):

```sh
brew install nutria-lang/brew/nutria
nutria --version
```

Without Homebrew, download the [latest release](https://github.com/nutria-lang/nutriac/releases/latest)
for your platform, unpack it and run the binary (use `./nutria` or put it on
your PATH). No Go installation is required.

Expand the example above (or open the [source file](examples/exhaustive_domains/main.nutria)),
then save it as `main.nutria`:

```sh
nutria main.nutria
nutria --check --tests main.nutria
nutria test main.nutria
nutria inspect --format=json main.nutria
```

The `--check` form also works on earlier releases; the source tree supports
`nutria check --tests main.nutria` as a command. Use the
[CLI workflow guide](docs/language/cli-workflow.md) for formatting,
interactive experimentation and syntax migration.

## What you can build

| Example | What it shows |
| --- | --- |
| [Job state machine](examples/enum_state_machine) | Records, enums, guarded transitions and testable policy logic. |
| [Datetime waiver](examples/datetime_waiver) | Reproduce a CI expiry decision using explicit timestamps. |
| [Log cleanup](examples/log_cleanup) | Transform text without dropping empty fields. |
| [Sales report](examples/sales_report) | Read JSON and produce a summary using local packages. |
| [SARIF summary](docs/language/examples/sarif_summary) | Stream findings from a large JSON report on the native CLI. |
| [Page-size properties](examples/property_testing) | Exhaustive range tests and seeded integer properties. |
| [Embedded inventory](examples/embedded_inventory) | Go-owned typed callbacks with separately granted read and write operations. |

[Browse all examples](examples) or read the [language tour and idioms](https://nutrialang.org/effective-nutria/).

## Embed in Go

Use Nutria as a scripting or policy layer inside a Go application. The host
owns credentials, I/O, registered callbacks and per-run grants; guest code
does not obtain those permissions merely by importing a package.

```go
package main

import (
    "context"
    "log"
    "os"

    nutria "github.com/nutria-lang/nutriac"
)

func main() {
    err := nutria.Run(context.Background(), nutria.RunOptions{
        Source: "pkg main\nfun Main() { Println(\"Hello from Nutria\") }",
        Stdout: os.Stdout,
    })
    if err != nil {
        log.Fatal(err)
    }
}
```

This example grants no filesystem, network or host callback access; stdout is explicitly supplied.
See the [embedding guide and runnable examples](examples/go_embed) and
[typed host adapters](docs/language/host-adapters.md) for scoped integrations.

## Documentation and tooling

- [Quickstart](https://nutrialang.org/quickstart/) · [Effective Nutria](https://nutrialang.org/effective-nutria/) · [Language specification](docs/language/spec.md)
- [Runtime and library reference](docs/language/runtime.md) · [Local API docs](docs/language/doc.md) (text or JSON)
- [Testing](docs/language/testing.md) · [Effect inspection](docs/language/effects.md) · [Diagnostics](docs/language/diagnostics.md)
- [Collection transforms](docs/language/experimental-parallel.md) · [Datetime](docs/language/datetime.md) · [REPL](docs/language/repl.md)
- [VS Code](editors/vscode) · [Zed](editors/zed) · [Vim / Neovim](editors/vim) · [Formatter](docs/language/cli-workflow.md#formatting)
- [Official agent skills](docs/agent-skills/README.md) · Write, test, optimize, evaluate policies, handle I/O and embed Nutria in Go agents.
- [Benchmarks and reproducible workloads](docs/performance/README.md) · [Implementation decisions](docs/adr/README.md)

## Project status

Nutria is pre-1.0. Pin a release for reproducible workflows;
see the [release notes](https://github.com/nutria-lang/nutriac/releases)
before upgrading.

| Build | Purpose |
| --- | --- |
| Regular | Default released interpreter and standard library. |
| Accelerated | Separate native distribution; opt in to the hybrid executor using `--experimental-vm`. |
| Source experiments | Build-tag-only research, including [JSONPath](docs/language/experimental-jsonpath.md), [prepared programs](docs/adr/0052-immutable-compiled-programs.md) and [sealed workspaces](docs/language/experimental-workspace.md). Not part of the standard CLI. |

See the [accelerated edition decision](docs/adr/0043-separate-accelerated-edition.md)
and [executor research](docs/adr/0034-hybrid-executor-selection.md)
for the scope and measured tradeoffs.

## Contributing

Contributions are welcome. Start with the [contributor guide](CONTRIBUTING.md),
[open issues](https://github.com/nutria-lang/nutriac/issues) or the
[implementation decisions](docs/adr/README.md).

## License

Nutria-owned code is licensed under the [Apache License, Version 2.0](LICENSE),
including the experimental VM where present. [NOTICE](NOTICE) records copyright
and third-party terms. Versions already distributed under MIT keep those
terms; see the [historical MIT notice](licenses/MIT-historical.txt).
