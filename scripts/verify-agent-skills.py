#!/usr/bin/env python3
"""Exercise the Nutria skill pack in place, using trusted local binaries."""
import argparse
import json
from pathlib import Path
import shutil
import subprocess
import sys
import os
import tempfile

HERE = Path(__file__).resolve().parent
DEFAULT_SKILLS = HERE / "skills" if (HERE / "skills").is_dir() else HERE.parent / ".agents" / "skills"
SKILL_NAMES = {"write-nutria", "test-nutria", "optimize-nutria", "nutria-io", "nutria-policy", "nutria-embed"}


def require(condition, message):
    if not condition:
        raise SystemExit(message)


def run(*args, data=b"", status=0, cwd=None, timeout=45):
    proc = subprocess.run([str(a) for a in args], input=data, capture_output=True,
                          timeout=timeout, cwd=cwd, env={**os.environ, "GOWORK": "off"})
    require(proc.returncode == status,
            f"Unexpected exit {proc.returncode} for {args}\n"
            + (proc.stdout + proc.stderr).decode(errors="replace"))
    return proc


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--nutria", default="nutria", help="standard native Nutria CLI")
    parser.add_argument("--skills-dir", type=Path, default=DEFAULT_SKILLS)
    parser.add_argument("--go", help="optional Go executable for the host example")
    parser.add_argument("--repo", type=Path, help="test the Go example against this Nutria source checkout")
    opts = parser.parse_args()
    exe = shutil.which(opts.nutria)
    require(exe, "Provide the path to Nutria via --nutria")
    exe = str(Path(exe).resolve())
    root = opts.skills_dir.resolve()
    require({p.parent.name for p in root.glob("*/SKILL.md")} == SKILL_NAMES, "Unexpected skill catalog")
    if opts.repo and not opts.go:
        parser.error("--repo requires --go")
    print(run(exe, "--version").stdout.decode().strip())
    for query, name in [("text.TryLoad", "TryLoad"), ("text.TryCreate", "TryCreate"), ("text.IsBlank", "IsBlank"),
                        ("result.Failure", "Failure"), ("test.EqualAll", "EqualAll"),
                        ("list.ParallelMap", "ParallelMap")]:
        doc = json.loads(run(exe, "doc", "--format=json", query).stdout)
        require(doc.get("schema_version") == 1, "Unsupported doc schema")
        exports = [x for p in doc["packages"] for x in p.get("exports", [])]
        require(len(exports) == 1 and exports[0]["name"] == name,
                f"Installed export mismatch: {query}")
    totals = [0, 0]

    def check(binary, entry, tests, output, flags=(), data=b""):
        require(run(binary, "fmt", entry).stdout.replace(b"\r\n", b"\n") ==
                entry.read_bytes().replace(b"\r\n", b"\n"), f"Formatting differs in {entry}")
        run(binary, "check", "--tests", *flags, entry)
        if tests:
            rows = run(binary, "test", "--diagnostic-format=json", entry).stdout.splitlines()
            results = [json.loads(row) for row in rows]
            require(len(results) == tests and all(row["status"] == "pass" for row in results),
                    f"Unexpected test results for {entry}: {results}")
            totals[0] += len(results)
            totals[1] += sum(row.get("coverage", {}).get("exercised", 0) for row in results)
        actual = run(binary, *flags, entry, data=data)
        require(actual.stdout == output and not actual.stderr, f"Unexpected output from {entry}")
        print(f"PASS {entry.parent.name} ({tests} tests)")

    def path(skill, name):
        return root / skill / "assets" / name / "main.nutria"

    check(exe, path("write-nutria", "gate"), 1, b"1\n")
    check(exe, path("write-nutria", "tally"), 2, b"warn 2\ninfo 1\n")
    before, after = [path("optimize-nutria", k) for k in ("before", "after")]
    for entry in (before, after):
        check(exe, entry, 2, b"3000\n")
    check(exe, path("optimize-nutria", "reduction"), 3, b"34 34\n34\n")
    limits = path("test-nutria", "limits")
    check(exe, limits, 4, b"10\n")
    run(exe, "test", "--match", "reservations conserve stock", "--replay=4,5", limits)
    report = path("nutria-io", "report")
    check(exe, report, 2, b'{"remaining":0}\n', ("--caps=" + str(report.with_name("read.json")),))
    effects = json.loads(run(exe, "inspect", "--format=json", report).stdout)["entry"]
    require("fs.read" in effects["effects"], "File read missing in effect report")
    denied = run(exe, report, status=1)
    require(not denied.stdout and b"N3024" in denied.stderr, "Expected a file permission diagnostic")
    stream = path("nutria-io", "stream")
    check(exe, stream, 0, b"2\n", data=b'{"jobs":[1,2]}')
    bad = run(exe, stream, status=1, data=b'{"jobs":[1,2]} trailing')
    require(not bad.stdout and b"invalid_json" in bad.stderr, "Expected no partial count on invalid input")
    print("PASS replay, effect inspection, denied read and malformed stdin")
    compare = root / "optimize-nutria/scripts/compare.py"
    pair = run(sys.executable, compare, before, after, "--pairs", "3", "--nutria", exe)
    require(json.loads(pair.stdout)["pairs"] == 3, "Comparison failed")
    mismatch = run(sys.executable, compare, before, limits, "--pairs", "3",
                   "--nutria", exe, status=2)
    require(b"output mismatch" in mismatch.stderr, "Comparison accepted unequal outputs")
    print("PASS benchmark parity and mismatch checks")
    policy = path("nutria-policy", "release")
    check(exe, policy, 4, b"Publish revision-42\n")
    report = json.loads(run(exe, "inspect", "--format=json", policy).stdout)
    rows = [row for row in report["functions"] if row["name"] == "Decide"]
    require(report["schema_version"] == 2 and len(rows) == 1
            and rows[0]["pure"] and not rows[0]["unknown"] and rows[0]["effects"] == [],
            "Policy decision must have no inferred effects")
    if opts.go:
        go = shutil.which(opts.go)
        require(go, "Go executable not found")
        go = str(Path(go).resolve())
        with tempfile.TemporaryDirectory() as work:
            copied = Path(work) / "host"
            shutil.copytree(root / "nutria-embed" / "assets" / "host", copied)
            if opts.repo:
                repo = opts.repo.resolve()
                require((repo / "go.mod").is_file(), "Nutria module not found")
                run(go, "mod", "edit", "-replace", f"github.com/nutria-lang/nutriac={repo}", cwd=copied)
            run(go, "test", "-mod=mod", "./...", cwd=copied, timeout=180)
            actual = run(go, "run", "-mod=mod", ".", cwd=copied, timeout=180)
            require(actual.stdout == b"true\nprovider writes: 1\n",
                    "Unexpected host example output")
        print("PASS Go host grant, denial, operational error and cancellation tests")
    else:
        print("SKIP Go host example (supply --go to include it)")
    print(f"PASS {totals[0]} tests including {totals[1]} generated property inputs")


if __name__ == "__main__":
    main()
