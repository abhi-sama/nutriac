#!/usr/bin/env python3
"""Stage-one paired fresh/compiled samples and full verifier.

Run from any directory; results JSON to stdout. Timing samples alternate
order. Never runs a live host or network request.
"""
import json, os, pathlib, platform, re, statistics, subprocess, tempfile

ROOT = pathlib.Path(__file__).resolve().parents[2]
EXP = pathlib.Path(__file__).resolve().parent
ENV = dict(os.environ, CGO_ENABLED="0", GOMAXPROCS="1")
EXPERIMENT = "nutria_experimental_prepared_program"
ACCEL = (ROOT / "scripts/accelerated-build-tags.txt").read_text().strip()

def capture(cmd, cwd, env):
    return subprocess.run(list(map(str, cmd)), cwd=cwd, env=env,
                          text=True, capture_output=True, check=True)

def row(binary, cwd, name, benchtime):
    # Anchor every segment of a Go nested benchmark name.
    pattern = "/".join("^" + x + "$" for x in name.split("/"))
    raw = capture([binary, "-test.run=^$", "-test.bench="+pattern,
                   "-test.benchtime="+benchtime, "-test.benchmem",
                   "-test.cpu=1"], cwd, ENV).stdout
    matches = [x for x in raw.splitlines() if x.startswith(name + "\t") or
               x.startswith(name + " ") or x.startswith(name + "-1\t")]
    if len(matches) != 1 or "PASS" not in raw:
        raise RuntimeError("missing/ambiguous benchmark: "+raw)
    line = matches[0]
    match = re.search(r"([\d.]+) ns/op.*?(\d+) B/op\s+(\d+) allocs/op", line)
    if not match:
        raise RuntimeError("missing allocation metrics: "+line)
    return dict(ns_op=float(match[1]), bytes_op=int(match[2]), allocs_op=int(match[3]), raw=line)

def medians(rows):
    return {key: statistics.median(s[key] for s in rows) for key in rows[0] if key!="raw"}

out = {"platform": platform.platform(), "go": capture(["go","version"],ROOT,ENV).stdout.strip(), "profiles": {}}
with tempfile.TemporaryDirectory(prefix="nutria-prepared-bench-") as d:
    for profile,tags in [("regular",EXPERIMENT),("accelerated",EXPERIMENT+" "+ACCEL)]:
        e = pathlib.Path(d)/("experiment-"+profile+".test")
        c = pathlib.Path(d)/("compiler-"+profile+".test")
        for binary,pkg in [(e,"./experiments/state-machine-verification"),(c,"./compiler")]:
            subprocess.run(["go","test","-c","-tags",tags,"-o",str(binary),pkg],cwd=ROOT,env=ENV,check=True)
        jobs = [(e,EXP,"BenchmarkCompiledWire/PrepareOnly","100ms")]
        for n in [1,64]:
            jobs += [(e,EXP,f"BenchmarkCompiledWire/Batch{n}/{mode}","100ms")
                     for mode in ["Fresh","ColdCompiled","WarmCompiled"]]
        jobs += [(c,ROOT/"compiler",f"BenchmarkProgramHostDispatch/{mode}","100ms")
                 for mode in ["Fresh","ColdCompiled","WarmCompiled"]]
        jobs += [(e,EXP,f"BenchmarkCompiledVerification/{mode}","1x")
                 for mode in ["Fresh","WarmCompiled"]]
        samples = {name:[] for _,_,name,_ in jobs}
        for i in range(5):
            for binary,cwd,name,seconds in (jobs if i%2==0 else reversed(jobs)):
                samples[name].append(row(binary,cwd,name,seconds))
        out["profiles"][profile] = dict(samples=samples,medians={k:medians(v) for k,v in samples.items()})
        # Write progress to stderr; never interleave timing data.
        print(profile+" complete",file=__import__("sys").stderr,flush=True)
print(json.dumps(out,indent=2))
