# ADR 0044: Avoid empty scope allocation for single-return closures

**Status:** Proposed (local experiment), [#93](https://github.com/nutria-lang/nutriac/issues/93).
Baseline: v0.53.0, `f32df2f53cfe4f1944b28db4bb86f69da385597f`.

## Context

A caller can capture a compiled immutable regex and use it in
`list.Filter` or `list.ParallelFilter`:

```nutria
let rx = regex.Compile("(?i)\\b(free|win|winner|claim|prize|cash|urgent|txt|offer)\\b")
let matches = list.Filter(messages, fun(s) { return regex.Match(rx, s) })
```

The engine already uses Go's compiled `Regexp.MatchString`. Profiling the
original 5,574-message UCI SMS benchmark found 5,574 empty lexical scope
allocations per completed transform, from `machine.blockWhen`: a validated
anonymous function template never opted into the existing no-locals path.
An allocation-profile run attributed 105,906 allocation objects to this
site over 19 serial transforms. The uninstrumented engine-only scan took
about 25.7 ms; calling the metered native regex function directly took about
25.3 ms, versus 26–29 ms for the interpreter's Filter. The regexp engine
dominates the original workload's wall time.

## Decision

Mark an anonymous function template with a **single return statement** as
having no local bindings. Its parameter slots and immutable capture snapshot
already live in the call frame. Reuse `blockWhen`'s existing no-locals path.
The enclosing function, multi-statement closures and all nested functions
retain their independently chosen lexical-scope representation. No change
to regex semantics, engine, API, capture ownership, function eligibility,
parallel guard, output allocation policy, metering, evaluation order,
error location or cancellation checkpoints. No speculative kernel, cache,
extra worker state or runtime dispatch. The general optimization also
benefits non-regex single-return closures.

```mermaid
flowchart TD
    A[Validated anonymous function template] --> B{Exactly one return statement?}
    B -->|Yes| C[Existing no-locals frame path]
    B -->|No| D[Existing lexical scope path]
    C --> E[Normal call, expression checks and native dispatch]
    D --> E
    E --> F[Ordered result or original diagnostic]
```

## Measurements

Apple M1, Go 1.27.4, pinned actual SMS source and exact ordered output.
Seven randomized paired 150-ms blocks at the indicated scheduler slots;
the serial Filter uses one slot, while explicit ParallelFilter uses one,
two, four or eight slots. All 558 selected messages agree with the original
v0.50 benchmark. Both revisions bill exactly **587,222 steps** on the
preloaded transform and have zero replay. Allocation bytes are cumulative,
not peak RSS.

| Workload | Median ms before → after | B/op before → after | allocs/op before → after |
| --- | ---: | ---: | ---: |
| Serial Filter | 26.589 → 26.380 | 60,256 → 15,664 | 5,577 → 3 |
| ParallelFilter 1 | 26.845 → 26.578 | 63,496 → 18,904 | 5,589 → 15 |
| ParallelFilter 2 | 14.002 → 13.895 | 66,756 → 22,141 | 5,594 → 20 |
| ParallelFilter 4 | 7.556 → 7.662 | 73,126 → 28,534 | 5,604 → 31 |
| ParallelFilter 8 | 5.740 → 5.754 | 87,082 → 41,252 | 5,626 → 51 |

Paired median speedups are 1.011×, 1.002×, 1.007×, 1.008×, 1.001×.
No repeatable meaningful latency win on this expensive regex. The serial
allocation count falls **99.95%** and cumulative bytes fall **74.0%**.
All-/no-match controls use the same real messages with simpler patterns,
five randomized paired 75-ms blocks at four scheduler slots:

| Control | Median ms before → after | allocs/op before → after | Paired speedup |
| --- | ---: | ---: | ---: |
| All-match serial | 1.086 → 0.964 | 5,577 → 3 | 1.127× |
| All-match 4-worker | 0.405 → 0.370 | 5,604 → 30 | 1.095× |
| No-match serial | 1.714 → 1.590 | 5,576 → 2 | 1.080× |
| No-match 4-worker | 0.571 → 0.531 | 5,603 → 29 | 1.079× |
| Anonymous callback only, no regex, 5,574 calls | 0.209 → 0.150 | 5,575 → 1 | 1.399× |
| Named callback only, no regex | 0.148 → 0.148 | 1 → 1 | 0.998× |

The six pinned ordinary ParseSalesReport, EvalLoopCalls, EvalFractal128,
EvalWordCount1001, EvalRankRows1024 and RunSalesReport controls have paired
speedups spanning 0.994–1.014× with unchanged allocation counts. RunSalesReport
cumulative byte medians differ by two bytes; other byte medians are equal.
These are same-host measurements; not claims about a different CPU or Go
release.

## Reproduce

No third-party SMS text is checked into the repository. Use the public
[UCI SMS Spam Collection](https://archive.ics.uci.edu/dataset/228/sms+spam+collection),
with the member hash from the original benchmark. The optional benchmark
rejects a changed projection or changed result digest. Prepare the JSON
outside the checkout:

```sh
curl --fail --location 'https://archive.ics.uci.edu/static/public/228/sms+spam+collection.zip' -o sms.zip
python3 - <<'PY'
import hashlib, json, zipfile
from pathlib import Path
b = zipfile.ZipFile("sms.zip").read("SMSSpamCollection")
assert hashlib.sha256(b).hexdigest() == "7d039a24a6083ed9ef0f806ebad56bbb976e3aeb8de05669173bfdc4996c239d"
messages = [line.split("\t", 1)[1] for line in b.decode("utf8").splitlines()]
assert len(messages) == 5574
out = json.dumps(messages, separators=(",", ":"), ensure_ascii=False).encode()
assert hashlib.sha256(out).hexdigest() == "ec071a543cbf3557b09ddd7724127409b50934f790028a830d9a8a0c189f4a3f"
Path("messages.json").write_bytes(out)
PY
```

Use the same benchmark source in both pinned revisions, with the corpus
path set to an absolute path. From a clone containing both revisions,
prepare the separate benchmark binaries (outside your working tree):

```sh
export NUTRIA_SMS_JSON=/absolute/path/messages.json
work=$(mktemp -d)
git worktree add --detach "$work/before" f32df2f53cfe4f1944b28db4bb86f69da385597f
git worktree add --detach "$work/after" 63385f30ff58bbbe57aa95a5c1bc8e2c5e3926c4
cp "$work/after/compiler/regex_callback_benchmark_test.go" "$work/before/compiler/"
(cd "$work/before" && go test -c -o "$work/before.test" ./compiler)
(cd "$work/after" && go test -c -o "$work/after.test" ./compiler)
```

Run seven paired 150-ms blocks with a fixed random seed, randomizing
both workload and revision order per block. The workload labeled 0
uses ordinary serial Filter at one scheduler slot; 1, 2, 4 and 8 invoke
ParallelFilter with the corresponding slots. Run on an otherwise idle
native host. Each subprocess checks the pinned input/result, step count
and replay parity. Keep the printed raw pairs and compute speedup as
the median of the individual before/after ratios:

```sh
python3 - "$work" <<'PY'
import os, random, statistics, subprocess, sys
from pathlib import Path

root = Path(sys.argv[1])
rng = random.Random(93530)
pairs = {w: [] for w in (0, 1, 2, 4, 8)}
for block in range(7):
    workloads = list(pairs)
    rng.shuffle(workloads)
    for w in workloads:
        editions = ["before", "after"]
        rng.shuffle(editions)
        sample = {}
        for edition in editions:
            env = dict(os.environ, GOMAXPROCS=str(max(1, w)))
            out = subprocess.check_output([
                str(root / (edition + ".test")), "-test.run=^$",
                "-test.bench=^BenchmarkCompiledRegexCallbacks$/^filter$/^" + str(w) + "$",
                "-test.benchmem", "-test.benchtime=150ms",
                "-test.count=1",
            ], env=env, text=True)
            line = next(x for x in out.splitlines()
                        if x.startswith("BenchmarkCompiledRegexCallbacks/"))
            fields = line.split()[2:]
            metrics = {unit: float(value) for value, unit in
                       zip(fields[::2], fields[1::2])}
            assert metrics["steps/op"] == 587222
            assert metrics["workerRuns/op"] == (1 if w else 0)
            sample[edition] = metrics
        print(block, w, sample, flush=True)
        pairs[w].append((sample["before"], sample["after"]))

for w, samples in pairs.items():
    for metric in ("ns/op", "B/op", "allocs/op"):
        before = statistics.median(a[metric] for a, _ in samples)
        after = statistics.median(b[metric] for _, b in samples)
        print(w, metric, before, "->", after)
    print(w, "paired speedup", statistics.median(
        a["ns/op"] / b["ns/op"] for a, b in samples))
PY
```

For selectivity controls, use the same procedure with five blocks,
seed 93531, 75-ms samples, four scheduler slots and workloads 0 and 4
(remove the original-regex fixed step assertion; verify equal steps
between revisions for each pattern). Set `NUTRIA_SMS_PATTERN=all`
or `none` for selectivity controls; the default original ordered output SHA256 is
`77377e27d8ebc186f702acea86480022dd5988868adf4bc5e42169ef31735c26`.
The engine, metered native and named/anonymous callback controls exclude
source load, JSON decode, compilation and collection materialization.

The documented seven-pair procedure was independently rerun: serial allocation
counts again fell from 5,577 to 3 and bytes from 60,256 to 15,664. Paired
median speedups ranged from 0.991–1.009×; the latency conclusion remains parity.

## Consequences

Remove unnecessary allocation at its source rather than lowering regex
calls into a separate execution engine. Do not pursue a specialized regex
kernel or replace Go regexp without new CPU-bound evidence. The change
does not introduce a language feature or require default activation tags.
