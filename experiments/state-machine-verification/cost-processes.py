#!/usr/bin/env python3
"""Cold-process elapsed time and maximum RSS, separate from Go benchmem.
Run from any directory: python3 experiments/state-machine-verification/cost-processes.py.
Writes JSON to stdout. Builds test-only binaries in a temporary directory.
"""
import argparse, json, os, pathlib, platform, re, statistics, subprocess, tempfile, time

ROOT = pathlib.Path(__file__).resolve().parents[2]
EXP = pathlib.Path(__file__).resolve().parent
ENV = dict(os.environ, CGO_ENABLED="0", GOMAXPROCS="1")
DARWIN = platform.system() == "Darwin"
if not DARWIN and platform.system() != "Linux":
    raise SystemExit("Maximum RSS parser supports Darwin and Linux")
TIME = ["/usr/bin/time", "-l" if DARWIN else "-v"]
TAGS = (ROOT / "scripts/accelerated-build-tags.txt").read_text().strip()
parser = argparse.ArgumentParser(description=__doc__)
parser.add_argument("--full-verifier-only", action="store_true", help="measure full unchanged verification, Go versus Nutria")
args = parser.parse_args()


def build(args):
    subprocess.run(["go", *args], cwd=ROOT, env=ENV, check=True)


def measure(cmd, cwd, expected=None):
    t0 = time.perf_counter_ns()
    p = subprocess.run(TIME + list(map(str, cmd)), cwd=cwd, env=ENV,
                       text=True, capture_output=True, check=True)
    elapsed = time.perf_counter_ns() - t0
    if expected is not None and p.stdout != expected:
        raise RuntimeError(f"unexpected stdout {p.stdout!r}")
    if str(cmd[0]).endswith(".test") and ("Benchmark" not in p.stdout or "PASS" not in p.stdout):
        raise RuntimeError("benchmark did not execute")
    if "verifier" in pathlib.Path(cmd[0]).name and not json.loads(p.stdout)["suite_passed"]:
        raise RuntimeError("verification did not pass")
    if DARWIN:
        rss = int(re.search(r"(\d+)\s+maximum resident set size", p.stderr).group(1))
    else:
        rss = int(re.search(r"Maximum resident set size \(kbytes\):\s+(\d+)", p.stderr).group(1)) * 1024
    return {"elapsed_ns": elapsed, "max_rss_bytes": rss}


with tempfile.TemporaryDirectory(prefix="nutria-cost-") as d:
    temp = pathlib.Path(d)
    single = temp / "single" / "main.nutria"
    single.parent.mkdir()
    single.write_text((EXP / "cost-single.nutria.txt").read_text())
    batch = temp / "batch" / "main.nutria"
    batch.parent.mkdir()
    batch.write_text((EXP / "cost-model.nutria.txt").read_text() + "\n" +
                     (EXP / "cost-fixtures.nutria.txt").read_text() +
                     "\nfun Main() { Println(CostBatch(10000)) }")
    jobs = []
    if args.full_verifier_only:
        verifier = temp / "verifier"
        build(["build", "-o", str(verifier), "./experiments/state-machine-verification"])
        jobs.extend((f"regular/full-verifier/{engine}", [verifier, "-engine", engine, "-json"], ROOT, None) for engine in ["go", "nutria"])
    else:
        for label, tags in [("regular", []), ("accelerated", ["-tags", TAGS])]:
            cli = temp / f"nutria-{label}"
            internal = temp / f"compiler-{label}.test"
            public = temp / f"experiment-{label}.test"
            build(["build", *tags, "-o", str(cli), "./cmd/nutria"])
            build(["test", "-c", *tags, "-o", str(internal), "./compiler"])
            build(["test", "-c", *tags, "-o", str(public), "./experiments/state-machine-verification"])
            for mode, flags in [("reference", [])] + ([("experimentalVM", ["--experimental-vm"])] if tags else []):
                jobs += [(f"{label}/{mode}/CLI-single", [cli, *flags, single], single.parent, "true\n"),
                         (f"{label}/{mode}/CLI-batch10000", [cli, *flags, "--max-steps", "2000000", batch], batch.parent, "10000\n")]
                for bench in ["WarmStep", "WarmBatch10000", "FreshBatch10000"]:
                    jobs.append((f"{label}/{mode}/{bench}", [internal, "-test.run=^$", "-test.bench=^BenchmarkStateMachineCosts$/^"+mode+"$/^"+bench+"$", "-test.benchtime=1x"], ROOT / "compiler", None))
            for bench in ["GoSingle", "GoMixed10000", "EmbeddedScalarNoJSON", "EmbeddedFullWire1", "EmbeddedFullWire64", "EmbeddedSingleWireRunOnly"]:
                jobs.append((f"{label}/{bench}", [public, "-test.run=^$", "-test.bench=^BenchmarkTransitionCosts$/^"+bench+"$", "-test.benchtime=1x"], EXP, None))
    samples = {label: [] for label, *_ in jobs}
    for i in range(5):
        # Alternate order to avoid systematic first/last cache and thermal effects.
        for label, cmd, cwd, expected in (jobs if i % 2 == 0 else reversed(jobs)):
            samples[label].append(measure(cmd, cwd, expected))
    print(json.dumps({"platform": platform.platform(), "samples": samples,
                      "medians": {key: {metric: statistics.median(s[metric] for s in vals)
                                       for metric in ["elapsed_ns", "max_rss_bytes"]}
                                  for key, vals in samples.items()}}, indent=2))
