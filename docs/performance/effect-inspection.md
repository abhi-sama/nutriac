# Effect inspection prototype

The following are local development measurements, not release claims.
The pinned workload in `compiler/effects_test.go` generates chains of
20, 200 and 1,000 functions, each passing an incremented argument to the
next function, with a stdout effect at the end of the chain. These
fixtures are independent of changing example programs.

## Before vs newly added

Apple M1, macOS arm64, Go 1.27.4. The baseline binary was built from
v0.44.0 (ac074cb), the candidate from the working effect-inspection
branch, both using `go build -trimpath`. CLI medians are 30 interleaved
runs per mode after three warmups, with stdout discarded.

| CLI workload | Before | Candidate | Change |
| --- | ---: | ---: | ---: |
| Hello World | 5.282 ms | 5.359 ms | +1.5% |
| 200 functions, --check | 5.768 ms | 5.817 ms | +0.8% |

New command on the same 200-function fixture: `inspect --format=json`
6.091 ms versus the candidate's `--check` 5.846 ms in the same paired run.
No baseline inspection command existed.

## In-process checker versus new inspector

Five samples per configuration, 200 ms per sample; medians below exclude
CLI startup and JSON encoding. Both use the candidate's checker. Allocation
numbers are from the same runs; inspect performs the normal checker plus
additional inference and report construction.

| Chain | Check time | Inspect time | Check B/op | Inspect B/op | Check allocs/op | Inspect allocs/op |
| ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| 20 | 82.755 µs | 104.572 µs | 108,728 | 128,832 | 973 | 1,140 |
| 200 | 445.398 µs | 665.740 µs | 1,241,761 | 1,432,796 | 8,556 | 9,992 |
| 1,000 | 2.763 ms | 3.832 ms | 7,311,591 | 8,293,330 | 42,181 | 49,229 |

Reproduce the in-process comparison:

```sh
go test ./compiler -run '^$' -bench '^BenchmarkEffectInspection$' -benchmem -benchtime=200ms -count=5
```

The extra inspection cost is opt-in. Differences on ordinary startup and
`--check` are small in this run; these are not evidence of a general
speedup. Map and Filter parallelism is not implemented yet.

All four stripped release targets passed the existing 5% size guard.
The closest, Darwin ARM64, was 3,365,045 bytes against a 3,365,733-byte
limit (688 bytes remaining); reassess on the final signed commit.

## Private versus shared mutation

Comparison against merged effect inspection (908e025) on the same Apple
M1 and Go 1.27.4, with the same pinned chains. Three samples per
configuration, 150 ms each; medians below.

| Chain | Before inspect | Refined inspect | Change | Allocations before → after |
| ---: | ---: | ---: | ---: | ---: |
| 20 | 103.948 µs | 104.870 µs | +0.9% | 1,140 → 1,140 |
| 200 | 660.254 µs | 671.289 µs | +1.7% | 9,992 → 9,992 |
| 1,000 | 3.789 ms | 3.858 ms | +1.8% | 49,229 → 49,229 |

These chains contain no collection mutation; they measure the incremental
analysis overhead, not a mutation-heavy program. The ordinary checker
allocation counts remain unchanged. Ownership proof storage is allocated
only when inspecting functions with fresh mutable objects. Normal execution
does not run the inspector.

All four local candidate release-size checks passed. Darwin ARM64 was
3,365,672 compressed bytes against 3,365,733 (61 bytes remaining).
Recheck the exact signed commit before publication; no size budget changed.
