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

The static-site workload (#166) is an independently authored, synthetic
Reed-inspired generator. No original site files or articles are included.

- `static_site/`: frozen four-file Nutria program, seven invented Markdown
  templates, a synthetic draft, site metadata and CSS. The harness copies
  only the listed files, deterministically cycles the templates for 7, 25,
  50, 100 and 200 posts, and constructs matching exact read grants. A
  combined hash pins the raw program/data; separate hashes pin each actual
  materialized input set, manifest and grants.
- `golden-tar7.json`: 24 per-file SHA-256 digests independently checked
  against an actual v0.56.0 CLI build. Every scaled archive and the seven-post
  portable book also have an exact whole-output SHA-256 in the harness.
- `BenchmarkStaticSite` uses the native public run path, excludes materializing
  fixtures, and verifies each invocation's output outside the timer.
  `TestPinnedStaticSiteWorkload` additionally checks semantic output,
  archive structure and the exact passing step-budget boundary.
  See [initial measurements](../../../../docs/performance/static-site-regression.md).
- Keep this baseline unchanged even if adding a native API permits simpler
  code. A revised generator using the new API belongs to a separately
  named fixture, with the same expected content where possible.


The additive #161 ByteLen variant overlays only
`static_site_byte_len/archive.nutria` (SHA-256
`9d0da1074bbf956ab741738a932429ee287719375874d86811a04088a810bd57`)
in the disposable fixture, **after** verifying the unchanged v1
source and materialization hashes. `BenchmarkStaticSiteByteLen` measures
the same five tar workloads with the same output digests and limits.
See [ByteLen measurements](../../../../docs/performance/text-byte-length.md).
