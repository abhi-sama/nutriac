"""Held-out Nutria-only fixtures reconstructed from the December 13 tester
report. Separate from the synthetic cross-language corpus and its scores.
Where the original report included a snippet, retain its behavior rather
than disguising a documented language difference as a checker error.
"""
from pathlib import Path
import argparse
import json
import subprocess
import tempfile

FIXTURES = [
    ("wrong_arity",
     "pkg main\nfun Add(a,b) { ret a+b }\nfun Main() { Println(Add(1,2)) }\n",
     "pkg main\nfun Add(a,b) { ret a+b }\nfun Main() { Println(Add(1)) }\n", "3\n"),
    ("misspelled_field",
     "pkg main\nrec Job { count: Int }\nfun Main() { let j = Job { count: 2 }; Println(j.count) }\n",
     "pkg main\nrec Job { count: Int }\nfun Main() { let j = Job { count: 2 }; Println(j.coutn) }\n", "2\n"),
    ("mixed_literal_operands",
     "pkg main\nfun Main() { Println(\"a\" + \"1\") }\n",
     "pkg main\nfun Main() { Println(\"a\" + 1) }\n", "a1\n"),
    ("returned_closure",
     "pkg main\nfun Probe() { let f = fun() { ret 1 }; ret f() }\nfun Main() { Println(Probe()) }\n",
     "pkg main\nfun Probe() { let f = fun() { ret 1 }; ret f }\nfun Main() { Println(Probe()) }\n", "1\n"),
    ("discarded_result",
     "pkg main\nimport strconv\nfun Main() { let _ = strconv.TryParseInt(\"oops\"); Println(1) }\n",
     "pkg main\nimport strconv\nfun Main() { strconv.TryParseInt(\"oops\"); Println(1) }\n", "1\n"),
    ("empty_ascending_range",
     "pkg main\nfun Main() { let xs = []; for i := 0..<Len(xs) { Println(i) } }\n",
     "pkg main\nfun Main() { let xs = []; for i := 0..Len(xs)-1 { Println(i) } }\n", ""),
]

def classify(binary, source, expected):
    check=subprocess.run([binary,"--check",str(source)],capture_output=True,text=True,timeout=10)
    if check.returncode:
        return "static_reject",check.stderr.replace(str(source),"$CASE/main.nutria").strip()
    run=subprocess.run([binary,str(source)],capture_output=True,text=True,timeout=10)
    if run.returncode:
        return "runtime_contained",run.stderr.replace(str(source),"$CASE/main.nutria").strip()
    return ("correct" if run.stdout==expected else "silent_wrong"),run.stdout

def main():
    ap=argparse.ArgumentParser()
    ap.add_argument("--nutria",required=True)
    ap.add_argument("--out",required=True,type=Path)
    args=ap.parse_args()
    results=[]
    with tempfile.TemporaryDirectory(prefix="nutria-historical-") as tmp:
        for name,good,bad,expected in FIXTURES:
            for kind,code in [("good",good),("bad",bad)]:
                folder=Path(tmp)/name/kind
                folder.mkdir(parents=True)
                src=folder/"main.nutria";src.write_text(code)
                outcome,detail=classify(args.nutria,src,expected)
                results.append({"case":name,"variant":kind,"outcome":outcome,"detail":detail})
                if kind=="good" and outcome!="correct":
                    raise RuntimeError(f"invalid historical control {name}: {detail}")
    args.out.write_text(json.dumps(results,indent=2)+"\n")
    for row in results:
        if row["variant"]=="bad":
            print(row["case"],row["outcome"])
    return 0

if __name__=="__main__":
    main()
