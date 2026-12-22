# Embedded host modules: inventory

A Go app registers two functions in the same module. Both use the same
compiler path: no inventory-specific code in the runtime. The warehouse is
in-memory; there are no credentials, shell commands, or network calls.

- `Lookup(sku: String) -> Result<Item>` declares `inventory.read`.
- `Reserve(sku: String, quantity: Int) -> Result<Reservation>` declares
  `inventory.write`. The grant separately limits it to SKU TEA and 1–4 units.

Run from the Nutria repository root with the supported Go toolchain:

```sh
go test ./...
go test -race ./compiler ./examples/embedded_inventory
go run ./examples/embedded_inventory
```

## Embedder API

- `RunOptions.HostModules` registers names, parameter and result schemas,
  effect declarations and trusted Go callbacks. Supported schema types:
  Int, Float, Bool, String, module-local records, and Lists of those types
  (`List<T>` in Go-side metadata only). Successful results always use the
  existing Nutria `Result` type. Go-side aggregates are `[]any` and
  `map[string]any` with exactly the declared fields; numbers are `int64`
  and `float64`. Aggregates are recursively copied, scalars are immutable,
  and no Go pointers or SDK clients cross the boundary.
- `RunOptions.HostGrants` gives exact per-run function grants. A grant can
  inspect validated, copied arguments without altering the callback's copy.
  No grant means the run stops before the callback; it is not a recoverable
  result. A callback can return a simple error code for operational failure.
- `CheckHost` runs the embedded parse/link preflight without invoking Go
  grants or callbacks. It rejects missing imports/functions, wrong direct
  arity and provably wrong argument literals. Dynamic values are validated at
  the boundary. The report contains **declared signatures and effects**,
  not inferred effects for the program. No change to stock CLI inspection.
- Limits include 16 calls per run by default, bounded input per call, and
  cumulative host output (4,096 value nodes / 64 KiB of string payload).
  These are logical transfer bounds, not measurements of Go heap use or
  caps on provider response I/O. The existing script step budget also applies.
- The callback and grant are trusted Go code. They must respect cancellation,
  keep returned collections stable during copying, and apply provider-side
  authorization and limits independently. A cancellation, malformed result,
  or later script failure does not roll back an already completed write.
  Use host-side task/transaction design for that. Do not mutate registration
  options concurrently while the embedder is reading them.

The API does not support arbitrary Go imports, effects-based Go sandboxing,
streaming, or cross-runtime handles. The
`inventory.nutria.txt` file is embedded by the Go host, not part of stock
CLI example discovery.
