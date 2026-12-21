"""Print the exact generated source for one case and variant."""
import argparse
from corpus import CASES
from render import LANGUAGES, render

if __name__=="__main__":
    p=argparse.ArgumentParser()
    p.add_argument("case")
    p.add_argument("language",choices=LANGUAGES)
    p.add_argument("--variant",default="good")
    a=p.parse_args()
    selected=next((c for c in CASES if c.name==a.case),None)
    if selected is None:p.error("unknown case")
    mutation=next((m for m in selected.mutations if m.name==a.variant),None)
    if a.variant!="good" and mutation is None:p.error("unknown mutation")
    print(render(selected,a.language,mutation),end="")
