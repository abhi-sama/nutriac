#!/usr/bin/env python3
"""Matched legacy JSON, compiled JSON and typed entry samples; full verifier and process RSS.

Run from any directory; results JSON to stdout. Timing samples alternate
order. Max RSS is process high water, including test harness/setup, not
retained program memory. Never runs a live host or network request.
"""
import json, os, pathlib, platform, re, statistics, subprocess, tempfile, time

ROOT = pathlib.Path(__file__).resolve().parents[2]
EXP = pathlib.Path(__file__).resolve().parent
ENV = dict(os.environ, CGO_ENABLED="0", GOMAXPROCS="1")
EXPERIMENT = "nutria_experimental_prepared_program"
ACCEL = (ROOT / "scripts/accelerated-build-tags.txt").read_text().strip()
DARWIN = platform.system() == "Darwin"
if not DARWIN and platform.system() != "Linux":
    raise SystemExit("RSS measurement supports Darwin and Linux")
TIME = ["/usr/bin/time", "-l" if DARWIN else "-v"]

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

def process(binary, mode, workload):
    env = dict(ENV, NUTRIA_TYPED_PROCESS=mode, NUTRIA_TYPED_WORKLOAD=workload)
    t0 = time.perf_counter_ns()
    r = capture(TIME+[binary, "-test.run=^TestTypedProgramProcess$", "-test.v"], EXP, env)
    elapsed = time.perf_counter_ns()-t0
    witness = "1000 single calls" if workload=="single1000" else "full verifier 28315 outcomes 747 batches"
    if witness not in r.stdout or "PASS" not in r.stdout:
        raise RuntimeError("process didn't perform work: "+r.stdout)
    rss = int(re.search(r"(\d+)\s+maximum resident set size", r.stderr)[1]) if DARWIN else int(re.search(r"Maximum resident set size \(kbytes\):\s+(\d+)",r.stderr)[1])*1024
    return dict(elapsed_ns=elapsed, max_rss_bytes=rss, raw=r.stdout)

def medians(rows):
    return {key: statistics.median(s[key] for s in rows) for key in rows[0] if key!="raw"}

out = {"platform": platform.platform(), "go": capture(["go","version"],ROOT,ENV).stdout.strip(), "profiles": {}}
with tempfile.TemporaryDirectory(prefix="nutria-prepared-bench-") as d:
    for profile,tags in [("regular",EXPERIMENT),("accelerated",EXPERIMENT+" "+ACCEL)]:
        e = pathlib.Path(d)/("experiment-"+profile+".test")
        c = pathlib.Path(d)/("compiler-"+profile+".test")
        for binary,pkg in [(e,"./experiments/state-machine-verification"),(c,"./compiler")]:
            subprocess.run(["go","test","-c","-tags",tags,"-o",str(binary),pkg],cwd=ROOT,env=ENV,check=True)
        jobs = [(e,EXP,"BenchmarkTypedProgram/CompileOnly","100ms")]
        for n in [1,64]:
            jobs += [(e,EXP,f"BenchmarkTypedProgram/Batch{n}/{mode}","100ms")
                     for mode in ["FreshJSON","ColdJSON","WarmJSON","ColdTyped","WarmTyped"]]
        jobs += [(c,ROOT/"compiler",f"BenchmarkProgramHostDispatch/{mode}","100ms")
                 for mode in ["Fresh","ColdCompiled","WarmCompiled"]]
        jobs += [(e,EXP,f"BenchmarkTypedFullVerification/{mode}","1x")
                 for mode in ["FreshJSON","WarmJSON","WarmTyped"]]
        # Original #125 wire controls remain unchanged, distinct from the
        # matched source with CheckedStep and typed batch wrappers.
        for n in [1,64]:
            jobs += [(e,EXP,f"BenchmarkCompiledWire/Batch{n}/{mode}","100ms")
                     for mode in ["Fresh","WarmCompiled"]]
        samples = {name:[] for _,_,name,_ in jobs}
        for i in range(5):
            for binary,cwd,name,seconds in (jobs if i%2==0 else reversed(jobs)):
                samples[name].append(row(binary,cwd,name,seconds))
        processes = [(mode,work) for work in ["single1000","full"] for mode in ["fresh","json","typed"]]
        peaks = {mode+"/"+work:[] for mode,work in processes}
        for i in range(5):
            for mode,work in (processes if i%2==0 else reversed(processes)):
                peaks[mode+"/"+work].append(process(e,mode,work))
        out["profiles"][profile] = dict(samples=samples, medians={k:medians(v) for k,v in samples.items()},
            process_samples=peaks, process_medians={k:medians(v) for k,v in peaks.items()})
        # Write progress to stderr; never interleave timing data.
        print(profile+" complete",file=__import__("sys").stderr,flush=True)
print(json.dumps(out,indent=2))
