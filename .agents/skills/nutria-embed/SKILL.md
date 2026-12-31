---
name: nutria-embed
description: Embed regular Nutria programs in Go services and AI agent runners. Use for scoped host functions, typed adapters, trusted grants, data boundaries, cancellation, denied actions, and side-effect-safe integration using nutria.Run and CheckHost.
license: Apache-2.0
compatibility: Go 1.21 or later and the regular github.com/nutria-lang/nutriac Go module; sample pins v0.58.0.
---

# Embed Nutria in an agent runner

1. Pin the Go module revision and read its actual API (`go doc github.com/nutria-lang/nutriac.RunOptions`, `go doc github.com/nutria-lang/nutriac.HostFunction`). For guest standard library operations use the matching `nutria doc --format=json package.Function` if a compatible CLI is available. Do not introduce unavailable source-only APIs. Missing metadata is unknown.
2. Start with a single-source program and `nutria.Run(ctx, nutria.RunOptions{Source: source, Stdout: writer})`. This does not implicitly load host files or packages. Keep SDK clients and secrets in Go. A host module registers a small, fixed signature under a `host/name` import. Do not expose arbitrary subprocess execution, URLs, file paths or reflection to a model-created script.
3. Each operation has a distinct grant keyed by the exact registered path and function. A trusted grant predicate validates the concrete arguments and current approval before the callback runs. Reject blank identifiers and require exact identity matching. A registration, an effect label or a guest-created record is not a grant. Use the minimum authority and a bounded `HostCallLimit`. A missing or false grant terminates the run, whereas an operational host error is a recoverable Result.
4. Use supported Go boundary values: `int64`, finite `float64`, Bool, valid UTF-8 String, `[]any` for declared `List<T>`, and declared nominal records in `map[string]any`. These are host schema strings, not Nutria language collection contracts. Do not return arbitrary Go values, pointers or confidential data. Validate semantic constraints on the provider side.
5. Call `nutria.CheckHost(ctx, opts)` before execution to check signatures. It does not invoke callbacks or grant predicates, and its returned catalog is not a reachable-call or permission report. Use a per-run context deadline, narrow capabilities and explicit host call limits; Go owns provider cancellation, I/O, memory limits and isolation. Regular RunOptions has no caller-adjustable `MaxSteps` field; interpreter limits still apply.
6. Test allowed, missing and false grants, operational failures, bad argument shapes, cancellation, bounded calls and exact side-effect counts. Never assume cancellation or a subsequent script failure rolls back a completed host write. Capture outcomes and receipts in trusted storage; inspect before retrying an ambiguous operation.

## Runnable local example

Copy [assets/host](assets/host) to an isolated directory. The module pins the regular release; no infrastructure credentials or network services are used. Go may need to obtain the pinned module dependency (use trusted vendoring/cache when offline).

```sh
cd assets/host
go test -mod=readonly ./...
go run -mod=readonly .
```

The example's callback performs a local counter update only when an exact trusted approval matches the requested revision. It proves preflight does not perform an action, checks denied and operational-error paths, and reports observed writes separately from guest output. Use a real trusted provider implementation with independent authorization, idempotency and audit evidence.

Baseline [host adapter documentation](https://github.com/nutria-lang/nutriac/blob/v0.58.0/docs/language/host-adapters.md) and [embedding examples](https://github.com/nutria-lang/nutriac/tree/v0.58.0/examples/embedded_inventory).
