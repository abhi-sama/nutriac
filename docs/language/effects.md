# Inspect effects

Use the source-only inspector to understand what a native entry package may do:

```sh
nutria inspect examples/inspect_effects/main.nutria
nutria inspect --format=json examples/inspect_effects/main.nutria
```

Inspection parses, checks and links local source files and imports. It does
not run Main, invoke callbacks, read program data, consume stdin, read
environment variables or the clock for the program, or use runtime grants.
Invalid source produces the ordinary checker diagnostics on stderr and a
nonzero exit status, with no partial report.

The entry summary includes possible effects of Main and its transitive
calls. The function list includes every named function and record method
in the linked package graph, including unused functions. Test blocks are
not included in the entry report. Each row identifies the declaration by
package, name, source-relative file and line, so similarly named imported
packages do not get conflated. Recursive calls converge to a common
conservative summary; conditional branches are not evaluated.

## Categories

| Effect | Meaning |
| --- | --- |
| `args.read` | Read the invocation arguments. |
| `clock.read` | Read the wall clock. |
| `env.read` | Access a granted environment variable. |
| `fs.create` | Request creation through the filesystem adapter. Native CLI creation is not available yet. |
| `fs.read` | Read or request a file-backed stream. |
| `mutation` | Replace a collection element, mutate a List/Dict/Set, or advance a random generator. |
| `net.https` | Request HTTPS data. |
| `random.read` | Obtain system entropy. Creating a seeded generator is not an entropy read. |
| `stdin.read` | Read or request a stdin-backed stream. |
| `stdout.write` | Write to the program's logical stdout stream, including redirected or host-captured output. |
| `test.assert` | Invoke a test assertion. |

Local scalar reassignment, fresh allocation and internal bookkeeping in
a standard operation do not count as collection mutation. Mutating even
a locally created collection is reported in v1. No ownership or escape
analysis is attempted.

A row reports `pure` only when it has no classified effects and no unknown
effects. `may_fail` is independent: deterministic operations can fail
(e.g. division by zero, invalid dynamic operands, runtime contracts).
It is a conservative indicator of possible ordinary runtime failures,
not a termination proof or a guarantee against execution limits.
An error-valued Result is not an exception. A pure summary does not
prove that every argument is immutable, or guarantee safe concurrent use
of externally mutable inputs.

Call targets are resolved conservatively, including known named functions,
direct local closures, and known record methods. Effects from an uncalled
closure are not added to its creator. Indirect calls that cannot be resolved,
or iteration over an unknown potentially file-backed or stdin-backed stream,
produce `unknown`. Unknown never means safe; known effects in the same
function are retained. The inspector does not infer precise effects through
arbitrary higher-order parameter bindings. A collection method using a
callback, such as Sorted, also includes the callback's inferred effects.

The JSON report has `schema_version: 1`, an `entry` summary and a
`functions` array in stable source order. Categories are sorted. A consumer
should reject an unknown schema version and treat `unknown: true` as an
incomplete analysis, not as authorization to execute. A structurally valid
program with unknown effects still produces a report and a successful
inspection status.

Inspection is neither a permission grant nor a sandbox. Runtime capability
checks remain authoritative; this report tracks categories, not exact hosts,
file paths or environment variable names. No effect contracts, concurrency,
or change to Map/Filter semantics is introduced by this slice.
