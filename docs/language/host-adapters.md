# Embedded Go host adapters

A Go application can expose a small, explicitly registered API to a Nutria
script. The host owns SDK clients, credentials, authorization, and all actual
I/O. Neither installing a Go module nor registering a function grants the
script permission to call it. Stock CLI and Playground cannot load these
modules, and there is no arbitrary Go import or reflection API.

```go
opts := nutria.RunOptions{
    Source: source,
    HostModules: []nutria.HostModule{{
        Path: "host/catalog",
        Functions: []nutria.HostFunction{{
            Name: "Lookup", Params: []string{"String"}, Result: "Int",
            Effects: []string{"catalog.read"},
            Call: func(ctx context.Context, args []any) nutria.HostResult {
                if args[0] != "TEA" {
                    return nutria.HostResult{Code: "not_found"}
                }
                return nutria.HostResult{Value: int64(3)}
            },
        }},
    }},
    HostGrants: map[string]nutria.HostGrant{
        "host/catalog.Lookup": func(ctx context.Context, args []any) bool {
            return args[0] == "TEA"
        },
    },
}
err := nutria.Run(ctx, opts)
```

The supplied `source` could be:

```nutria
pkg main

import host/catalog

fun Main() {
    match catalog.Lookup("TEA") {
        ok(count) {
            Println(count)
        }
        err(code, _) {
            Println(code)
        }
    }
}
```

Set `opts.Stdout` to capture or display output. Without it, stdout is discarded.
See the [runnable inventory example](../../examples/embedded_inventory) for
record results, lookup-only and write-enabled runs, and a separate write grant.

## Contracts and grants

- Each module path starts with `host/`; the remainder is one lowercase ASCII
  identifier. Function and record names begin with an uppercase ASCII letter;
  fields begin with a lowercase letter. Names are case-sensitive and bounded;
  reserved keywords are rejected.
- `Params` and `Result` are Go-side schemas: `Int` (`int64`), `Float`
  (finite `float64`), `Bool` (`bool`), `String` (valid UTF-8), `List<T>` (`[]any`),
  or a module-local nominal record declared with `HostRecord` and `HostField`
  (`map[string]any` with exactly the declared fields). Lists and records may
  nest; recursive schemas are rejected. No arbitrary dictionaries, handles,
  Go pointers, interfaces or implicit numeric conversions cross the boundary.
- A successful `HostResult{Value: ...}` is a Nutria `ok(value)`. An operational
  failure is `HostResult{Code: "not_found"}` (1–32 ASCII lowercase letters,
  digits or underscores, beginning with a letter). Return only one of value
  or code. Error messages are generic; do not put secrets in error codes.
- A grant is keyed by exact `host/module.Function`. Its predicate receives a
  validated copy of the arguments, separate from the callback's copy. Missing
  or false grants stop the run with `N3020`, before the callback executes.
  Invalid payloads, exceeded limits, panics and invalid host results also stop
  the run, rather than being recoverable operation failures.
- The host must decide grants, even if an untrusted agent proposes the source
  or requests capabilities. Registration metadata and guest-created records
  are not proof of authority, approvals, or provider provenance.

## Checking and resource limits

`nutria.CheckHost(ctx, opts)` performs embedded parse/link preflight without
running code, grants or callbacks. It rejects unavailable imports, missing
exports (including function values), direct arity mismatches, incompatible
argument literals, and provably incompatible host record fields, including
nested list literals. Nominal records must match their declaration. Dynamic
arguments are validated before a callback is invoked. The returned signatures
are the **registered catalog**, including unused functions, not a reachable
call report or proof that the script can execute successfully. Declared
`Effects` are metadata supplied by trusted Go code, not permission grants or
inferred effect guarantees; host calls must not be assumed pure.

Each run has its own registry, grants, and counters. Limits: 8 modules, 16
functions and 16 records per module, 16 fields per record, 8 parameters and
8 effect categories per function, and 12 schema/value nesting levels. The
logical transfer budget is 4,096 nodes and 64 KiB string bytes per argument
batch and cumulatively across successful results. Each attempted authorized
call counts toward the default 16-call limit (`HostCallLimit` up to 128).
Interpreter steps are also charged. Configuration must remain stable while
being read; returned aggregates must be stable while copied. No mutable Go
list or record storage is shared with the guest.

## Trust boundary

Callbacks and grant predicates are trusted Go code, running in the same
process. They must enforce provider authorization, side-effect limits,
concurrency safety and cooperative context cancellation. Nutria cannot stop
an independently blocked callback, cap provider memory/I/O, or undo a completed
write when a later error occurs. A recovered provider panic stops the run with
a generic diagnostic, not the panic payload. Process isolation, deadlines,
OS quotas and network restrictions belong to the outer execution host. For
agent systems use narrow per-task grants, bound approvals to concrete inputs,
and keep audit and side-effect receipts in trusted host storage.
