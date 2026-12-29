#!/usr/bin/env python3
"""Reproduce the alternating five-pair #125 embedding experiment.

Run in any directory; binaries are temporary, output is plain go bench text
with pair and order headings. No production source or benchmark pins change.
"""
import os
from pathlib import Path
import subprocess
import tempfile

ROOT = Path(__file__).resolve().parents[2]
EXP = ROOT / "experiments" / "state-machine-verification"
COMP = ROOT / "compiler"
ENV = dict(os.environ, CGO_ENABLED="0", GOMAXPROCS="1")


def run(cmd, cwd):
    return subprocess.run(cmd, cwd=cwd, env=ENV, check=True, text=True,
                          stdout=subprocess.PIPE).stdout


def compiler_row(path, phase):
    return f"^BenchmarkMatchedEmbedding$/^{path}$/^{phase}$"


def go_row(path):
    return f"^BenchmarkTransitionCosts$/^{path}$"


def pairs():
    # Source overhead and original execution; then identical-source input
    # and output contrasts. Reverse test order on odd-numbered pairs.
    for phase in ("Parse", "Link", "Public", "PreparedMain"):
        yield "compiler", compiler_row("OriginalScalar", phase), compiler_row("OriginalWire", phase)
    for phase in ("Public", "PreparedMain"):
        yield "compiler", compiler_row("Matched_scalar_json", phase), compiler_row("Matched_json_json", phase)
        yield "compiler", compiler_row("Matched_json_bool", phase), compiler_row("Matched_json_json", phase)
        yield "compiler", compiler_row("Matched_scalar_bool", phase), compiler_row("Matched_json_json", phase)
    yield "experiment", go_row("EmbeddedSingleWireRunOnly"), go_row("EmbeddedFullWire1")
    yield "experiment", go_row("EmbeddedScalarNoJSON"), go_row("EmbeddedFullWire1")


def main():
    with tempfile.TemporaryDirectory(prefix="nutria-embedding-matched-") as d:
        bins = {name: str(Path(d) / name) for name in ("compiler", "experiment")}
        run(["go", "test", "-c", "./compiler", "-o", bins["compiler"]], ROOT)
        run(["go", "test", "-c", "./experiments/state-machine-verification",
             "-o", bins["experiment"]], ROOT)
        for pkg, a, b in pairs():
            cwd = COMP if pkg == "compiler" else EXP
            for i in range(5):
                order = (a, b) if i % 2 == 0 else (b, a)
                print(f"PAIR {pkg} {i + 1}/5 {a} :: {b}", flush=True)
                for pat in order:
                    out = run([bins[pkg], "-test.run=^$", f"-test.bench={pat}",
                               "-test.benchmem", "-test.benchtime=100ms",
                               "-test.count=1", "-test.cpu=1"], cwd)
                    lines = [l for l in out.splitlines() if l.startswith("Benchmark")]
                    if len(lines) != 1:
                        raise RuntimeError(f"unexpected row(s) {pat}: {out}")
                    print(lines[0], flush=True)


if __name__ == "__main__":
    main()
