"""Save stable per-variant outcomes without temp paths or wall-time noise."""
import argparse
import hashlib
import json
import re
from pathlib import Path
from statistics import median
from run import LANGUAGES, summaries

HERE=Path(__file__).resolve().parent

def sanitize(value):
    """Do not retain machine-specific account or scratch paths in snapshots."""
    if isinstance(value,str):
        value=value.replace(str(Path.home()),"$HOME")
        return re.sub(r"/(?:private/)?tmp/nutria-correctness-run-[^/\s]+","$RUN",value)
    if isinstance(value,list):return [sanitize(x) for x in value]
    if isinstance(value,dict):return {k:sanitize(v) for k,v in value.items()}
    return value

def main():
    p=argparse.ArgumentParser()
    p.add_argument("report",type=Path)
    p.add_argument("--out",type=Path,required=True)
    p.add_argument("--historical",type=Path)
    a=p.parse_args()
    raw=json.loads(a.report.read_text())
    if raw.get("invalid_controls"):
        p.error("invalid controls: this report is not a scoreable benchmark")
    rows=raw["results"]
    # Preserve at least one independently observed witness per mutant and
    # language, static rejection diagnostic, and all aggregate counts.
    stable=[]
    for r in rows:
        z={k:r[k] for k in ("case","category","variant","language","good","outcome")}
        if "diagnostic" in r:
            z["diagnostic"]=r["diagnostic"]
        if "observed" in r:
            failures=[o for o in r["observed"] if o["outcome"]!="correct"]
            z["checked_witnesses"]=len(r["observed"])
            if failures:
                z["first_failure"]=failures[0]
                if z["outcome"] != failures[0]["outcome"]:
                    z["dominant_failure"]=next(o for o in failures if o["outcome"]==z["outcome"])
        stable.append(z)
    snapshot={k:raw[k] for k in ("schema","corpus_sha256","versions","rust_overflow_checks","python_static_mode",
            "jobs","runtime_timeout_seconds","compile_timeout_seconds")}
    snapshot["runner_sha256"]=hashlib.sha256((HERE/"run.py").read_bytes()).hexdigest()
    snapshot["results"]=stable
    # Compare only comparable checker timing on a repeated run of the
    # same environment; parallel build times across languages are not ranked.
    snapshot["median_check_ms"]={
        l:round(median(r["check_ms"] for r in rows if r["language"]==l),3)
        for l in LANGUAGES if any(r["language"]==l for r in rows)}
    snapshot["summary"]=summaries(stable)
    if a.historical:
        snapshot["historical"]=json.loads(a.historical.read_text())
    a.out.parent.mkdir(parents=True,exist_ok=True)
    a.out.write_text(json.dumps(sanitize(snapshot),indent=2,ensure_ascii=False)+"\n")

if __name__=="__main__":
    main()
