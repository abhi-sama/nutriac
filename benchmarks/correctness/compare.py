"""Paired regression comparison. Never rank languages on different corpora."""
import argparse
import json
from pathlib import Path

def main():
    p=argparse.ArgumentParser()
    p.add_argument("before",type=Path)
    p.add_argument("after",type=Path)
    p.add_argument("--language",default="nutria")
    a=p.parse_args()
    before,after=(json.loads(f.read_text()) for f in (a.before,a.after))
    for name in ("schema","corpus_sha256","runner_sha256","rust_overflow_checks",
                 "python_static_mode","runtime_timeout_seconds"):
        if before.get(name)!=after.get(name):
            p.error(f"incomparable {name}; regenerate baseline intentionally")
    def load(report):
        return {(r["case"],r["variant"]):r for r in report["results"] if r["language"]==a.language}
    x,y=load(before),load(after)
    if not x or x.keys()!=y.keys():
        p.error("different or missing fixture sets")
    # Keep the baseline's independently witnessed denominator fixed.
    summary=before["summary"]
    excluded=set(summary["unconfirmed_mutants"]+summary["tool_error_mutants"])
    detected=[]
    lost=[]
    false_positives=[]
    other=[]
    for key in x:
        left,right=x[key],y[key]
        if left["good"]:
            if right["outcome"]!="correct":
                false_positives.append((key,right["outcome"]))
            continue
        if "/".join(key) in excluded:
            continue
        if left["outcome"]!="static_reject" and right["outcome"]=="static_reject":
            detected.append((key,left["outcome"]))
        elif left["outcome"]=="static_reject" and right["outcome"]!="static_reject":
            lost.append((key,right["outcome"]))
        elif left["outcome"]!=right["outcome"]:
            other.append((key,left["outcome"],right["outcome"]))
    print(json.dumps({"language":a.language,"new_static_rejections":detected,
                      "lost_static_rejections":lost,"invalid_good_controls":false_positives,
                      "other_changes":other},indent=2))
    return 1 if false_positives or lost else 0

if __name__=="__main__":
    raise SystemExit(main())
