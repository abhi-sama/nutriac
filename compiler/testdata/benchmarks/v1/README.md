# Benchmark fixtures v1

Frozen inputs copied byte-for-byte from the `examples/` tree at commit
`286b2b4a8a87ca9e7af4c28cfd91c27f2cc11bea`:

- `hello/main.nutria`: `CLIHello`
- `sales_report/`: `ParseSalesReport` and `RunSalesReport`
- `enum_state_machine/main.nutria`: enum and guarded-tuple state-machine
  benchmarks (the harness adds the timed transition loop)

Only files consumed by these benchmarks are included. Keep these files
unchanged when examples evolve or the formatter changes. Use a new
fixture or workload version for an intentional change and record a
separate baseline.
