#!/usr/bin/env python3
"""Regenerate docs/assets/nutria-live-coding.gif.

Run: python3 scripts/render-readme-demo.py

Development-only dependencies: Nutria v0.58.0 or newer with the demonstrated
CLI syntax, Python 3, rsvg-convert, ImageMagick's magick, Menlo and Helvetica
Neue (macOS). The checked-in GIF is the approved rendition; exact bytes can
vary with rendering-tool or font versions. No build or runtime dependency is
added. --verify-only executes the embedded source without rendering frames.

The animation presents the same behavior as examples/exhaustive_domains,
with Main earlier in the file and the syntax compacted for a single canvas.
"""
import argparse
from pathlib import Path
import re
import subprocess
import tempfile
from xml.sax.saxutils import escape

SOURCE = """// Declare the executable package.
pkg main

// Import the standard testing library.
import core/test

// Define the entry point.
fun Main() {
    Println(Transition(Phase.Idle, Event.Start, true))
}

// Name the possible states and events.
enum Phase { Idle, Running }
enum Event { Start, Stop }

// Decide the next state with explicit match arms.
fun Transition(phase: Phase, event: Event, enabled: Bool) Phase {
    if !enabled { return phase }
    match event {
        case Event.Start -> return Phase.Running
        case Event.Stop -> return Phase.Idle
    }
}

// Test all eight combinations using finite domains (:=).
test "all transitions"(phase := Phase, event := Event, enabled := Bool) {
    let next = Transition(phase, event, enabled)
    if !enabled {
        test.Equal(next == phase, true)
        return
    }
    test.Equal(next == Phase.Running, event == Event.Start)
}
"""
lines = SOURCE.splitlines()

# Layout and syntax colors for the approved animation.
W,H=1280,936
bg='#211b20'; pane='#30262b'; panel='#2b2227'; border='#554249'; fg='#f4e9e8'; mute='#bfa7ac'; peach='#ffc28c'; lilac='#e0baff'; green='#b9dfa3'; cyan='#a3d9df'
mono='Menlo'
def rect(x,y,w,h,fill,stroke=None,r=10):
    return f'<rect x="{x}" y="{y}" width="{w}" height="{h}" rx="{r}" fill="{fill}"'+(f' stroke="{stroke}" stroke-width="1"' if stroke else '')+'/>'
def t(x,y,s,size=20,color=fg,weight='400',font='Helvetica Neue',anchor='start'):
    return f'<text x="{x}" y="{y}" font-family="{font}" font-size="{size}" font-weight="{weight}" fill="{color}" text-anchor="{anchor}">{escape(str(s))}</text>'
reserved=set('pkg import enum fun if return match case test let'.split())
def highlighted(full,n):
    if full.lstrip().startswith("//"):
        return f'<tspan fill="#b89ca5">{escape(full[:n])}</tspan>'
    result=[]; inclusive=0
    for token in re.findall(r'"[^"]*"|[A-Za-z_][A-Za-z_0-9]*|\d+|->|:=|==|\s+|.',full):
        part=token[:max(0,n-inclusive)]
        inclusive+=len(token)
        if not part:break
        color=peach if token in reserved or token in ('->',':=','==','!') else green if token.startswith('"') or token in ('true','false') else lilac if token and token[0].isupper() else cyan if token.isdigit() else fg
        result.append(f'<tspan fill="{color}">{escape(part)}</tspan>')
    return ''.join(result)
starts=[i for i,line in enumerate(lines) if line.startswith('//')]
titles=[
    ('Package','Every executable starts in package main.'),
    ('Imports','Bring in the standard test package.'),
    ('Entrypoint','Main is where execution begins.'),
    ('Enums','Name the possible states and events.'),
    ('Transition','Describe behavior with explicit, readable branches.'),
    ('Exhaustive test','Use := to test every input combination.')
]
stages=[(start, (starts[j+1]-2 if j+1<len(starts) else len(lines)-1), *titles[j]) for j,start in enumerate(starts)]
def step_for(i):
    return next((j for j,(a,b,_,_) in enumerate(stages) if a<=i<=b),5)
def svg(i,n,run=0):
    stage=6 if run else step_for(i)
    title='Run and verify' if run else stages[stage][2]
    note='Check the program, run it, then test the whole domain.' if run else stages[stage][3]
    q=f'<svg xmlns="http://www.w3.org/2000/svg" width="{W}" height="{H}" viewBox="0 0 {W} {H}">'+rect(0,0,W,H,bg,r=0)
    q+=t(28,43,'nutria',32,peach,'700')+t(143,42,'Build a state machine',25,fg,'500')
    q+=t(1251,41,f'{stage+1:02d} / 07  ·  {title}',19,peach,'600',anchor='end')
    q+=t(28,72,note,18,mute)
    for j in range(7):
        q+=rect(1000+j*36,63,28,4,peach if j<=stage else border,r=2)
    q+=rect(24,91,1232,716,pane,border)
    q+=t(47,122,'main.nutria',18,peach,'600',mono)+t(1230,122,'Nutria',15,mute,'500',anchor='end')
    q+=f'<path d="M24 133 H1256" stroke="{border}"/>'
    # Whole code stays visible; cursor follows the expanding program.
    for k in range(i+1):
        y=154+k*19.9
        if k==i and not run:
            q+=rect(32,y-17,1216,20,'#413037',r=3)
        q+=t(69,y,k+1,13,'#a38d92','400',mono,'end')
        limit=len(lines[k]) if k<i or run else n
        q+=f'<text x="87" y="{y}" font-family="{mono}" font-size="18.5" xml:space="preserve">{highlighted(lines[k],limit)}</text>'
        if k==i and not run:
            q+=rect(87+limit*11.14,y-16,2,18,peach,r=0)
    q+=rect(24,818,1232,104,panel,border)
    if not run:
        q+=t(46,849,'TERMINAL',13,mute,'600')
        q+=t(46,882,'Ready when the program is complete.',18,mute,'400',mono)
    elif run==1:
        q+=t(46,847,'$ nutria check --tests main.nutria',18,peach,'400',mono)
        q+=t(46,885,'✓  Check passed',20,green,'500',mono)
    elif run==2:
        q+=t(46,847,'$ nutria main.nutria',18,peach,'400',mono)
        q+=t(46,885,'Phase.Running',22,green,'500',mono)
    else:
        q+=t(46,843,'$ nutria test main.nutria',17,peach,'400',mono)
        q+=t(46,873,'PASS all transitions (exhaustive: 8/8 inputs reached an assertion)',18,green,'400',mono)
        q+=t(46,901,'1 passed, 0 failed',18,green,'400',mono)
        q+=rect(1147,837,87,62,'#344133',green,10)+t(1190,866,'8/8',23,green,'700',mono,'middle')+t(1190,886,'inputs',12,green,'500',anchor='middle')
    return q+'</svg>'

def render(directory, output):
    args=['magick']; idx=0
    frames=directory
    def frame(i,n,delay,run=0):
        nonlocal idx
        out=frames/f'{idx:03d}.png'; idx+=1
        subprocess.run(['rsvg-convert','-o',str(out)],input=svg(i,n,run).encode(),check=True)
        args.extend(['-delay',str(delay),str(out)])
    for i,s in enumerate(lines):
        if not s:
            continue
        cuts=[]
        # Type in short bursts, not letters at a distracting 60 FPS.
        step=8 if s.startswith("//") else 7 if len(s)<38 else 10
        first=len(s)-len(s.lstrip())
        cuts=list(range(first+step,len(s),step))+[len(s)]
        end_stage=any(i==b for a,b,_,_ in stages)
        for ci,cut in enumerate(cuts):
            duration=18 if ci+1<len(cuts) else (125 if end_stage else (115 if s.startswith('//') else 35))
            if i==0 and ci+1==len(cuts): duration=120
            frame(i,cut,duration)
    for stage,dur in [(1,200),(2,250),(3,850)]:
        frame(len(lines)-1,len(lines[-1]),dur,stage)
    args+=['-loop','0','-colors','96','-layers','Optimize',str(output)]
    subprocess.run(args,check=True)
    print('frames',idx,'source lines',len(lines))

def verify(directory):
    """Check the example and ensure the displayed results are authentic."""
    source = directory / "main.nutria"
    source.write_text(SOURCE, encoding="utf-8")
    subprocess.run(["nutria", "check", "--tests", str(source)], check=True)
    result = subprocess.check_output(["nutria", str(source)], text=True)
    expected = "Phase.Running"
    if result.strip() != expected:
        raise RuntimeError(f"Expected {expected!r}, got {result!r}")
    result = subprocess.check_output(["nutria", "test", str(source)], text=True)
    expected = (
        "PASS all transitions (exhaustive: 8/8 inputs reached an assertion)",
        "1 passed, 0 failed",
    )
    if tuple(result.strip().splitlines()) != expected:
        raise RuntimeError(f"Unexpected test results: {result!r}")
    print(result, end="")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--verify-only", action="store_true")
    parser.add_argument(
        "--output",
        type=Path,
        default=Path(__file__).resolve().parents[1] / "docs/assets/nutria-live-coding.gif",
    )
    options = parser.parse_args()
    with tempfile.TemporaryDirectory(prefix="nutria-readme-demo-") as directory:
        directory = Path(directory)
        verify(directory)
        if not options.verify_only:
            render(directory, options.output.resolve())


if __name__ == "__main__":
    main()
