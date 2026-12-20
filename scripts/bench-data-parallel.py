#!/usr/bin/env python3
"""Compare cold CLI execution for the pinned, local-only parallel experiment."""
import pathlib
import statistics
import subprocess
import sys
import time

if len(sys.argv) != 2:
    raise SystemExit("usage: python3 scripts/bench-data-parallel.py NUTRIA_BINARY")
binary = pathlib.Path(sys.argv[1]).resolve()
fixture = pathlib.Path(__file__).resolve().parents[1] / "compiler/testdata/benchmarks/parallel_v1/main.nutria"


def run(mode):
    started = time.perf_counter()
    p = subprocess.run(
        [binary, "--max-steps=10000000", fixture, mode],
        capture_output=True,
        check=True,
    )
    return (time.perf_counter() - started) * 1000, p.stdout


for op in ("map", "filter"):
    serial, parallel = "seq-" + op, "par-" + op
    expected = run(serial)[1]
    assert run(parallel)[1] == expected
    samples = {serial: [], parallel: []}
    for i in range(20):
        modes = (serial, parallel) if i % 2 == 0 else (parallel, serial)
        for mode in modes:
            elapsed, output = run(mode)
            assert output == expected, (mode, output, expected)
            samples[mode].append(elapsed)
    before, after = (statistics.median(samples[mode]) for mode in (serial, parallel))
    print(f"{op}: {before:.3f} ms -> {after:.3f} ms ({before / after:.2f}x), output: {expected.decode().strip()}")
