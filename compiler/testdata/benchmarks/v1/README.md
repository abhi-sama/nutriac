# Benchmark fixtures v1

Frozen inputs copied byte-for-byte from the `examples/` tree at commit
`286b2b4a8a87ca9e7af4c28cfd91c27f2cc11bea`:

- `hello/main.nutria`: `CLIHello`
- `sales_report/`: `ParseSalesReport` and `RunSalesReport`
- `enum_state_machine/main.nutria`: enum and guarded-tuple state-machine
  benchmarks (the harness adds the timed transition loop)

The review-policy workload is separately frozen from the #125 experiment at
`90938541d7fde66a8b88841d724dd0364fe1eb4e`:

- `review_policy/main.nutria`: exact `machine.nutria`, newline, independently
  specified 19-case `cost-fixtures.nutria.txt`, newline and a `Main` calling
  `CostBatch(4096)`. SHA-256:
  `02f1991546fa2376517d6bb82150c280eec2e871f1a59bd10cc6275721140901`.
  Consumed by `EvalReviewPolicyStep`, `EvalReviewPolicy4096` and
  `RunReviewPolicy4096`. The latter two check all 4,096 outcomes, including
  intentional rejections. The returned count `4096` is a checksum of checked
  transitions, not a count of accepted proposals. The smaller workload fits
  the normal runtime step cap; the experiment's 10,000-case timing remains
  separate. The fixture is independent of all future changes to the experiment.

Only files consumed by these benchmarks are included. Keep these files
unchanged when examples evolve or the formatter changes. Use a new
fixture or workload version for an intentional change and record a
separate baseline.
