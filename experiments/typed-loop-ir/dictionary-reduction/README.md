# Direct dictionary-key sums (experimental P1)

Stacked on 0459cfc, the P0 dedicated list sum and map-free lowering.

Recognize a single assignment with an accumulator, a dictionary iterator
and a literal string key, such as the unchanged Sales Report loop:

```nutria
for order := orders {
    sum = sum + order["cents"]
}
```

Compound addition and reversed addition are supported. Every dictionary
lookup is checked; mixed types, missing keys, sets, overflow, non-finite
results or insufficient logical steps cause interpreter replay without
committing values or steps. No intermediate collection, remembered key
values or dictionary copy. The bounded matcher is constant work and
never performs general lowering for unsupported dictionary bodies.
All previous threshold, cancellation and parallel-accounting guards
still apply. Only this exact reduction is optimized.

## Measurements

Apple M1, Go 1.27.4, CGO_ENABLED=0. Five alternating 100 ms samples
at each configuration; median times.

| Workload | P0 | P1 | Speedup |
|---|---:|---:|---:|
| Direct order total, 3,072 orders (preloaded) | 382.494 us | 46.706 us | 8.19x |
| Pre-extracted amounts | 5.543 us | 5.543 us | 1.00x |
| Extract then reduce | 446.744 us | 446.951 us | 1.00x |
| Full report, original 3 orders | 185.096 us | 184.917 us | 1.00x |
| Full report, derived 3,072 orders | 2,103.489 us | 1,769.444 us | 1.19x |
| Int list sum 20k | 34.749 us | 34.720 us | 1.00x |
| Float list sum 20k | 38.688 us | 38.540 us | 1.00x |

The 3,072-order input is 1,024 repetitions of the shipped three-order
fixture; no changes to the program. The direct reduction retains
21,510 steps and reduces 3,073 allocations to 2 (24,704 to 136 bytes
in the last paired run). The full report retains 30,789 steps, the
same output and 52,492 to 49,421 allocations. Source loading and JSON
processing remain outside the reduction; the 8.19x is not a whole-app
speedup. Original 3-order input remains below the threshold.
P0 range warm negative controls were within 1% of #66.

Normalized macOS ARM64 binary sizes (trimpath, no VCS metadata, stripped,
no build ID; gzip -n):

| Stage | Default raw / compressed | Opt-in raw / compressed |
|---|---:|---:|
| #66 | 7,902,738 / 3,323,872 | 7,953,874 / 3,338,811 |
| P0 | 7,902,738 / 3,323,872 | 7,953,762 / 3,339,822 |
| P1 | 7,902,738 / 3,323,872 | 7,953,762 / 3,343,076 |

These are normalized local builds, not release artifact size gates.
Default remains unchanged; opt-in compressed size grows 4,265 bytes
relative to #66. Full default/opt-in suites, vet and targeted race
tests passed. No default activation or public API change.
