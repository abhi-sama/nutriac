#!/usr/bin/env python3
"""Offline correctness benchmark. No packages, network access or feature changes."""
import argparse
import concurrent.futures
import hashlib
import json
import os
from pathlib import Path
import shutil
import statistics
import subprocess
import sys
import tempfile
import time

from corpus import CASES
from render import LANGUAGES, EXTENSIONS, render

HERE = Path(__file__).resolve().parent
ENV = dict(os.environ, GO111MODULE="off", GOWORK="off", GOPROXY="off",
           GOSUMDB="off", CGO_ENABLED="0", GOMAXPROCS="2", GOFLAGS="-p=2",
           PYTHONHASHSEED="0", PYTHONDONTWRITEBYTECODE="1")
LANG_VERSIONS = {"go": ["go","version"], "rust": ["rustc","--version"]}
CONFIRMED_RUNTIME = {"runtime_contained","runtime_budget","silent_wrong","timeout"}

def cmd(args, cwd, timeout):
    t = time.perf_counter_ns()
    try:
        p = subprocess.run(args,cwd=cwd,env=ENV,capture_output=True,
                           timeout=timeout,text=True,encoding="utf-8",errors="replace")
        return p.returncode,p.stdout,p.stderr,(time.perf_counter_ns()-t)/1e6
    except subprocess.TimeoutExpired:
        return None,"","timeout",(time.perf_counter_ns()-t)/1e6
    except OSError as e:
        return None,"",str(e),(time.perf_counter_ns()-t)/1e6

def clean(s, folder):
    return s.replace(str(folder), "$CASE").replace(str(HERE), "$SUITE").strip()[:800]

def make_one(job, root, nutria, run_timeout, compile_timeout):
    case, mutation, language = job
    identifier = mutation.name if mutation else "good"
    info = {"case":case.name,"category":case.category,"variant":identifier,
            "language":language,"good":mutation is None}
    folder = root / case.name / identifier / language
    folder.mkdir(parents=True,exist_ok=True)
    source = folder / ("main."+EXTENSIONS[language])
    source.write_text(render(case,language,mutation),encoding="utf-8")
    binary = folder / "program"
    if language == "nutria":
        check = [nutria,"--check",str(source)]
        execute = [nutria,str(source)]
    elif language == "go":
        check = ["go","build","-o",str(binary),str(source)]
        execute = [str(binary)]
    elif language == "rust":
        check = ["rustc","--edition=2021","-C","opt-level=0","-C","overflow-checks=yes",
                 "-A","warnings","-o",str(binary),str(source)]
        execute = [str(binary)]
    else:
        # Python's native compile-only check, with annotations but no mypy.
        check = None
        execute = [sys.executable,str(source)]
    if check is None:
        start=time.perf_counter_ns()
        try:
            compile(source.read_text(encoding="utf-8"),str(source),"exec")
            code,out,err=0,"",""
        except (SyntaxError,ValueError) as e:
            code,out,err=1,"",str(e)
        ms=(time.perf_counter_ns()-start)/1e6
    else:
        code,out,err,ms=cmd(check,folder,compile_timeout)
    info["check_ms"]=round(ms,3)
    if code is None:
        return dict(info,outcome="tool_error",diagnostic=clean(err,folder))
    if code != 0:
        diagnostic=clean(err or out,folder)
        # Unused variables can result incidentally from a mutation (e.g.
        # returning the new value leaves the saved old value unused).
        # Keep this separate from direct semantic/type/bounds rejection.
        if "declared and not used" in diagnostic:
            outcome="static_hygiene"
        elif any(msg in diagnostic for msg in ("internal compiler error","permission denied","no space left on device","failed to download")):
            outcome="tool_error"
        else:
            outcome="static_reject"
        return dict(info,outcome=outcome,diagnostic=diagnostic)

    observed=[]
    for ix,w in enumerate(case.witnesses):
        args=[str(w.a),str(w.b),*(str(x) for x in w.xs)]
        expected="\n".join(str(x) for x in (w.value,*w.after))+"\n"
        code,out,err,ms=cmd([*execute,*args],folder,run_timeout)
        if code is None:
            status="timeout" if err=="timeout" else "tool_error"
            obs={"witness":ix,"outcome":status,"diagnostic":clean(err,folder)}
        elif code != 0:
            diagnostic=clean(err or out,folder)
            status="runtime_budget" if "step limit" in diagnostic.lower() else "runtime_contained"
            obs={"witness":ix,"outcome":status,"diagnostic":diagnostic}
            if out:
                obs["partial_stdout"]=out[:200]
        elif out!=expected:
            obs={"witness":ix,"outcome":"silent_wrong","expected":expected,"actual":out[:400]}
        else:
            obs={"witness":ix,"outcome":"correct"}
        observed.append(obs)
        # Wrong output dominates any runtime failure in another witness.
        if obs["outcome"] in ("silent_wrong","tool_error") and mutation is not None:
            break
    priority=["tool_error","silent_wrong","timeout","runtime_budget","runtime_contained","correct"]
    outcome=next(x for x in priority if any(o["outcome"]==x for o in observed))
    if outcome=="correct" and mutation is not None:
        outcome="no_witness"
    return dict(info,outcome=outcome,observed=observed)

def summaries(results):
    variants={}
    for r in results:
        if not r["good"]:
            variants.setdefault((r["case"],r["variant"]),{})[r["language"]]=r["outcome"]
    admitted=set()
    uncertain=set()
    for key,bylang in variants.items():
        if "tool_error" in bylang.values():
            uncertain.add(key)
        elif any(out in CONFIRMED_RUNTIME for out in bylang.values()):
            admitted.add(key)
    out={}
    for category in ["all",*dict.fromkeys(c.category for c in CASES)]:
        sub={}
        for language in LANGUAGES:
            good=[r for r in results if r["good"] and r["language"]==language and
                  (category=="all" or r["category"]==category)]
            rows=[r for r in results if not r["good"] and r["language"]==language
                  and (r["case"],r["variant"]) in admitted and (category=="all" or r["category"]==category)]
            if not good and not rows:
                continue
            counts={k:sum(r["outcome"]==k for r in rows) for k in
                    ("static_reject","static_hygiene","runtime_contained","runtime_budget","timeout","silent_wrong","no_witness")}
            sub[language]={"admitted":len(rows),"controls":len(good),
                           "good_static_rejections":sum(r["outcome"].startswith("static_") for r in good),
                           "good_failures":sum(r["outcome"]!="correct" for r in good),**counts}
        if sub:out[category]=sub
    return {"admitted_mutants":len(admitted),"attempted_mutants":len(variants),
            "unconfirmed_mutants":[f"{x}/{y}" for x,y in sorted(set(variants)-admitted-uncertain)],
            "tool_error_mutants":[f"{x}/{y}" for x,y in sorted(uncertain)],"by_category":out}

def main():
    p=argparse.ArgumentParser()
    p.add_argument("--nutria",required=True,help="Exact executable to benchmark")
    p.add_argument("--nutria-label",default="unlabeled")
    p.add_argument("--out",type=Path,required=True)
    p.add_argument("--jobs",type=int,default=4)
    p.add_argument("--languages",nargs="+",choices=LANGUAGES,default=list(LANGUAGES))
    p.add_argument("--only",nargs="+",default=None)
    p.add_argument("--controls-only",action="store_true")
    p.add_argument("--run-timeout",type=float,default=2.0)
    p.add_argument("--compile-timeout",type=float,default=120.0)
    args=p.parse_args()
    if not 1<=args.jobs<=8:
        p.error("--jobs must be between 1 and 8")
    if not (args.run_timeout>0 and args.compile_timeout>0):
        p.error("timeouts must be positive")
    nutria=str(Path(args.nutria).resolve())
    if not Path(nutria).is_file():
        p.error("Nutria binary not found")
    cases=[c for c in CASES if args.only is None or c.name in args.only]
    if not cases or (args.only and set(args.only)-{c.name for c in cases}):
        p.error("unknown case name")
    versions={}
    for language in args.languages:
        if language in LANG_VERSIONS:
            if shutil.which(LANG_VERSIONS[language][0]) is None:
                p.error(f"missing {language} toolchain")
            versions[language]=subprocess.check_output(LANG_VERSIONS[language],text=True).strip()
        elif language=="python":
            versions[language]=sys.version.splitlines()[0]
        else:
            versions[language]={"label":args.nutria_label,
                "binary_sha256":hashlib.sha256(Path(nutria).read_bytes()).hexdigest()}
    digest=hashlib.sha256()
    for f in [HERE/"corpus.py",HERE/"render.py"]:
        digest.update(f.read_bytes())
    report={"schema":1,"corpus_sha256":digest.hexdigest(),"versions":versions,
            "rust_overflow_checks":True,"python_static_mode":"compile_only",
            "jobs":args.jobs,"runtime_timeout_seconds":args.run_timeout,
            "compile_timeout_seconds":args.compile_timeout,"results":[]}
    args.out.parent.mkdir(parents=True,exist_ok=True)
    with tempfile.TemporaryDirectory(prefix="nutria-correctness-run-") as tmp:
        root=Path(tmp)
        controls=[(c,None,l) for c in cases for l in args.languages]
        mutants=[(c,m,l) for c in cases for m in c.mutations for l in args.languages]
        def phase(jobs,label):
            with concurrent.futures.ThreadPoolExecutor(max_workers=args.jobs) as pool:
                results=list(pool.map(lambda job: make_one(job,root,nutria,args.run_timeout,args.compile_timeout),jobs))
            print(f"{label}: {len(results)} completed",flush=True)
            report["results"].extend(results)
            return results
        good=phase(controls,"Controls")
        failed=[r for r in good if r["outcome"]!="correct"]
        if failed:
            report["invalid_controls"]=failed
            report["summary"]=summaries(report["results"])
            args.out.write_text(json.dumps(report,indent=2)+"\n")
            print(json.dumps(failed,indent=2),file=sys.stderr)
            return 1
        if not args.controls_only:
            phase(mutants,"Mutations")
    report["summary"]=summaries(report["results"])
    args.out.write_text(json.dumps(report,indent=2)+"\n")
    print(json.dumps(report["summary"],indent=2))
    return 0

if __name__=="__main__":
    sys.exit(main())
