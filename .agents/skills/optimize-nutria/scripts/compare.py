#!/usr/bin/env python3
"""Compare two deterministic native Nutria entry files, including CLI startup."""
import argparse
import hashlib
import json
import os
from pathlib import Path
import platform
import shutil
from statistics import median
import subprocess
import time


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("before", type=Path)
    p.add_argument("after", type=Path)
    p.add_argument("--nutria", default="nutria", help="native executable")
    p.add_argument("--pairs", type=int, default=10)
    p.add_argument("--timeout", type=int, default=30, help="seconds per process")
    p.add_argument("--stdin", type=Path, help="same input bytes for each run")
    p.add_argument("--arg", action="append", default=[], help="script argument, repeatable")
    a = p.parse_args()
    if a.pairs < 3 or a.timeout < 1:
        p.error("use at least three pairs and a positive timeout")
    exe = shutil.which(a.nutria)
    if not exe:
        p.error("Nutria executable not found")
    paths = [f.resolve() for f in (a.before, a.after)]
    if not all(f.is_file() and f.suffix == ".nutria" for f in paths):
        p.error("provide two .nutria files")
    if paths[0].parent == paths[1].parent:
        p.error("use separate package directories to avoid loading sibling sources")
    data = a.stdin.read_bytes() if a.stdin else b""

    def launch(args):
        try:
            return subprocess.run([exe, *args], input=data, capture_output=True,
                                  timeout=a.timeout, check=False)
        except subprocess.TimeoutExpired:
            p.error("process timeout, timing discarded")

    def digest(b):
        return hashlib.sha256(b).hexdigest()

    version = launch(["--version"])
    if version.returncode:
        p.error("cannot determine CLI version")
    for f in paths:
        if launch(["check", "--tests", str(f)]).returncode:
            p.error(f"check failed for {f}, run nutria check --tests separately")
    samples = [[], []]
    reference = None
    # The untimed pair also checks parity before collecting measurements.
    for pair in range(-1, a.pairs):
        order = (0, 1) if pair < 0 or pair % 2 == 0 else (1, 0)
        for i in order:
            args = [str(paths[i]), *a.arg]
            started = time.perf_counter_ns()
            result = launch(args)
            elapsed = (time.perf_counter_ns() - started) / 1_000_000
            if result.returncode:
                p.error(f"{paths[i]} exited {result.returncode}, timing discarded")
            output = (result.stdout, result.stderr)
            if reference is None:
                reference = output
            if output != reference:
                p.error(f"output mismatch at {paths[i]}, timing discarded")
            if pair >= 0:
                samples[i].append(elapsed)

    def stats(values):
        mid = median(values)
        return {"median_ms": mid, "mad_ms": median(abs(x - mid) for x in values),
                "samples_ms": values}

    before, after = map(stats, samples)
    print(json.dumps({
        "scope": "native CLI wall time, fresh process per sample",
        "version": (version.stdout or version.stderr).decode(errors="replace").strip(),
        "binary_sha256": digest(Path(exe).read_bytes()),
        "system": platform.system(), "machine": platform.machine(),
        "logical_cpus": os.cpu_count(), "GOMAXPROCS": os.getenv("GOMAXPROCS"),
        "pairs": a.pairs, "stdin_bytes": len(data), "stdin_sha256": digest(data),
        "stdout_sha256": digest(reference[0]), "stderr_sha256": digest(reference[1]),
        "before": before, "after": after,
        "ratio_before_over_after": before["median_ms"] / after["median_ms"]
    }, indent=2))


if __name__ == "__main__":
    main()
