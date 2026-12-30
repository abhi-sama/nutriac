# Static-site workload baseline (v1, #166)

A reproducible, independently authored **synthetic** static-site generator
exercises a different part of Nutria than numeric loops and the review policy:
UTF-8 and escaped text, flat metadata, repeated regex suffix parsing, ordered
collections, SVG generation, HTML, Atom, sitemap, exact file reads, and
deterministic POSIX ustar packaging. No real blog content or original Reed
project files are in the repository. This is a new workload, not a historical
before/after comparison or an assertion that the fixture is a production SSG.

## Initial measurement

Five alternating paired in-process samples per profile on Apple M1,
macOS, Go 1.27.4, CGO disabled, GOMAXPROCS=1 and 250 ms sample targets.
Interpreter source: `57c9d0b410638bf5e539d306ed836bbf847effc2`.
All source changes in the benchmark branch are tests, fixtures, workflow,
scripts and documentation; the interpreter was not modified. Reference
evaluation in both profiles: accelerated means the tagged binary, not
automatic activation of the experimental VM. Each run is fresh, including
source/data reads, checks, parsing, linking, rendering and output to a
reused, pre-sized host buffer. Fixture materialization and output
verification are excluded. Four buffers bound the retained batch; every
timed invocation is checked against the pinned digest. Allocation counts
exclude the buffer's initial capacity and are cumulative allocations, not
peak memory.

| Workload | Regular ms (range) | Accelerated ms (range) | Regular B/op | Accelerated B/op | Regular allocs/op | Accelerated allocs/op | Billed steps | Output bytes | Default limit |
|---|---:|---:|---:|---:|---:|---:|---:|---:|---|
| Tar7 | 8.15 (8.00–8.43) | 8.12 (7.95–10.02) | 6,477,538 | 6,477,541 | 74,665 | 74,665 | 219,057 | 74,240 | pass |
| Book7 | 6.81 (6.72–8.45) | 6.92 (6.61–7.34) | 6,809,287 | 6,809,285 | 62,290 | 62,290 | 199,628 | 67,173 | pass |
| Tar25 | 21.90 (21.40–24.46) | 22.19 (21.51–22.89) | 18,957,297 | 18,957,293 | 196,456 | 196,456 | 566,478 | 131,584 | pass |
| Tar50 | 37.65 (37.60–40.56) | 38.61 (37.25–71.01) | 36,276,777 | 36,276,777 | 365,622 | 365,622 | 1,048,965 | 210,944 | step limit |
| Tar100 | 70.51 (68.07–72.85) | 71.44 (67.95–109.13) | 70,945,164 | 70,945,152 | 703,981 | 703,981 | 2,014,742 | 371,712 | step limit |
| Tar200 | 133.87 (128.21–137.03) | 150.86 (132.75–159.52) | 140,272,752 | 140,254,216 | 1,380,857 | 1,380,855 | 3,947,386 | 691,712 | step limit |

All samples used the exact same frozen input and output digests; byte counts
and steps match across profiles. The reference-mode timings are noisy on
some large accelerated samples, so these are baseline observations, not
claims of an accelerated-build speedup or a general slowdown. The default
one-million-step budget is used for Tar7, Book7 and Tar25, and the fixed
ten-million-step budget for the larger timed cases. The near-linear growth
in work and cumulative allocations is a useful concrete target for follow-up,
but the baseline alone does not identify which API dominates cost.

## Fresh CLI process memory and wall time

Separately launch a new process for every sample; includes startup and
stdout transport. Five CLI runs per case/profile, sequentially per profile;
median wall-clock includes process launch, parent capture, and `/usr/bin/time`
overhead. Peak RSS (MiB, 1,048,576 bytes) is for the **child process**,
not the Go test parent and not cumulative allocations. No Linux RSS
measurements yet.

| Workload | Regular CLI ms | Regular peak RSS MiB | Accelerated CLI ms | Accelerated peak RSS MiB |
|---|---:|---:|---:|---:|
| Tar7 | 19.43 | 17.05 | 19.38 | 17.23 |
| Book7 | 13.84 | 17.20 | 14.00 | 17.17 |
| Tar25 | 27.29 | 17.41 | 27.45 | 17.33 |
| Tar50 | 45.58 | 17.39 | 45.63 | 17.59 |
| Tar100 | 79.20 | 17.70 | 78.44 | 17.88 |
| Tar200 | 148.30 | 18.19 | 150.16 | 18.41 |

[Compact raw samples (CSV)](static-site-v1-samples.csv). Billed steps reported
by the internal meter were verified against a successful public run at that
exact budget and StepLimit at one less. Both the default-limit probes and
large-budget success paths are exercised in conformance tests. Future
optimizations may change the billed count or make scaled cases fit the
default budget; intentional changes need new documented measurements,
not changes to the v1 source, manifests or golden output.

## Reproduce

```sh
# Standard report, reference execution under each linked profile.
scripts/bench.sh -bench '^BenchmarkStaticSite$' -benchtime=250ms -count=5
NUTRIA_BENCH_PROFILE=accelerated scripts/bench.sh -bench '^BenchmarkStaticSite$' -benchtime=250ms -count=5

# Exact-output and step-boundary checks (native).
CGO_ENABLED=0 go test ./compiler -run '^TestPinnedStaticSiteWorkload$' -count=1 -v

# Fresh subprocess wall time and RSS. macOS /usr/bin/time -l reports bytes;
# GNU time on Linux reports KiB, which the test converts to bytes.
scripts/bench-static-site-resources.sh
NUTRIA_BENCH_PROFILE=accelerated scripts/bench-static-site-resources.sh
```

For paired in-process comparisons, build test binaries once with
`go test -c` (one with the exact tags in `scripts/accelerated-build-tags.txt`),
run from the compiler directory with `GOMAXPROCS=1`, alternate their order,
and use `-test.run '^$' -test.bench '^BenchmarkStaticSite$' -test.benchtime=250ms -test.cpu=1 -test.count=1`.
Do not compare absolute timing with shared CI hosts; their report remains
informational. No release-size budget, sandbox limit or production language
feature has changed.

The seven-post archive has exactly 24 expected files, including seven
stories, three topic archives, seven SVG covers, the icon, three site pages,
stylesheet, Atom and sitemap. UTF-8, raw HTML escaping, inline markup,
fenced code, XML namespaces/entries, local links, draft exclusion, fixed
ustar headers/checksum/byte sizes/padding/end markers and embedded offline
SVGs have independent structural checks. Withholding one existing post’s exact read grant also fails before emitting output. The seven-post per-file hashes
were cross-checked using an independently materialized fixture and the
installed v0.56.0 CLI. Whole-output and per-materialization hashes protect
the baseline against accidental fixture drift.

For #161, preserve these existing benchmark rows and compare an additive
fixture variant replacing byte sizing with the native API; keep the same
output digests. Likewise compare a #163 regex iteration variant after
establishing identical parsing semantics. A new fixture has a separate
baseline, never a silent update to v1.
