# #125: matched embedding and JSON cost attribution

**Measurement only; no runtime/API/JSON optimization.** Signed base
`0f9cedaef6084d295daa8eb747ba100474dbc313`, Apple M1 (darwin/arm64),
Go 1.27.4, regular profile, CGO disabled, GOMAXPROCS=1. The original
cost-grid single fixture pins the historic model even if the current
verification model gains new guards. This is not a new permanent performance
threshold; the frozen v1 regression fixture is unchanged.

## The original comparison is not an apples-to-apples codec comparison

The historical fresh public path compared 477.58µs for scalar/no JSON to
746.92µs for full wire (+269.34µs). Subtracting 28.7µs of isolated JSON/host
codec estimates suggested a possible 240µs residual, but those operations
were not measured on equal source or work.

| Original path | Scalar/no JSON | Wire |
| --- | ---: | ---: |
| Source bytes | 10,277 | 12,929 |
| Lexer tokens, including EOF | 2,349 | 3,000 |
| Functions | 11 | 22 |
| Input args | 0 / 0 bytes | 1 / 419 bytes |
| Stdout | 5 bytes (`true\n`) | 460 bytes (JSON outcome + newline) |
| Billed steps | 188 | 659 |

Scalar constructs typed input/output literals, calls `Step`, tests expected
typed state/action, and prints a Bool. Wire loads an array of Dicts,
decodes enum labels and constructs records, calls `Step` **and**
`TransitionInvariant`, maps output records/enums to Dicts, serializes JSON,
and emits a line. The Go full wire engine additionally marshals input,
bounds/captures output, splits lines, strictly decodes/validates shape and
checks expected outcomes. Its effect-inspection snapshot construction
(`newNutriaEngine`) is outside the timed rows in the original benchmark;
it is not a recurring source of the fresh-call gap.

The increase in source is material because public embedding starts fresh on
every invocation: validates options/args and source, parses, links and
validates a package, builds a machine, and calls Main. Linking a previously
mutated raw AST is unsafe in the current compiler, so each isolated link
benchmark prepares a fresh AST outside the measured interval.

## Alternating paired repeats (5 pairs, 100ms each)

Times are medians of each row; **paired delta** is the median of per-pair
destination-minus-baseline differences, not subtraction of independent
medians. Pair order alternates A/B, B/A. Counts and bytes are cumulative
allocations per operation, not retained memory.

| Comparison | Scalar µs | Wire µs | Paired delta µs | Scalar B / alloc | Wire B / alloc |
| --- | ---: | ---: | ---: | ---: | ---: |
| Parse original source | 412.83 | 588.55 | +176.10 | 773,864 / 6,177 | 1,086,616 / 7,816 |
| Link original fresh AST (parse untimed) | 70.27 | 100.60 | +29.60 | 37,016 / 362 | 48,672 / 446 |
| Prepared Main, capture output | 4.44 | 21.02 | +16.58 | 2,024 / 33 | 10,152 / 147 |
| Public embedded run-only, pre-encoded wire input | 476.32 | 688.80 | +212.45 | 815,538 / 6,574 | 1,148,337 / 8,413 |
| Original public full engine (host encode/strict decode included) | 477.63 | 717.52 | +239.41 | 815,585 / 6,575 | 1,160,584 / 8,643 |

Individual parse differentials range 171.39–178.79µs, link 28.99–31.12µs,
and prepared Main 16.48–16.65µs. In the full repeat the allocation gap
is ~345KB and 2,068 allocations; parse's +312,752 B and +1,639 allocations
is ~91% of the **byte** gap, strongly supporting unequal source preparation as
the major difference. The full repeat's difference is ~239µs rather than
exactly the historic 269µs. Differences in timing runs and isolated
instrumentation matter. Do not sum these measured rows into a claimed
conserved, exact latency breakdown.

## Same-source, same-transition experiment

Both scalar and JSON input paths run the exact **same 14,871-byte source,
3,491 tokens, 28 functions**, with the same pinned representative fixture.
Direct mode uses literal typed records, scalar mode takes the same fields
as flat invocation arguments and converts the enum labels/Bool values,
JSON mode parses the same original 419B argument and converts Dicts to
typed records. This is a fixed-fixture test, not an API for arbitrary scalar
input. All modes execute the actual historic Step, TransitionInvariant and
the same independent typed expected-outcome equality before producing output.
For each input mode, Bool writes the same 5 bytes; JSON writes the same exact
460 bytes as original wire output. Host comparison of output is untimed; the
shared Nutria typed assertion is intentionally measured identically in every
matched path.

| Prepared Main path | Median µs (five-sample grid) | B / alloc | Exact billed steps |
| --- | ---: | ---: | ---: |
| Direct typed, Bool | 12.31 | 2,888 / 58 | 572 |
| Direct typed, JSON | 19.48 | 6,792 / 79 | 705 |
| Scalar input, Bool | 13.58 | 2,816 / 62 | 623 |
| Scalar input, JSON | 20.48 | 6,720 / 83 | 756 |
| JSON input, Bool | 19.17 | 7,425 / 148 | 643 |
| JSON input, JSON | 26.30 | 11,328 / 169 | 776 |

These prepared-row medians from the separate grid differ modestly from the
alternating paired run below; do not compare them as if a runtime change
occurred. Pair repeats, same-source prepared Main, all positive:

| Contrast | Baseline µs | Destination µs | Paired delta µs | Exact billed steps |
| --- | ---: | ---: | ---: | ---: |
| Scalar→JSON input, same JSON output | 19.11 | 24.20 | +5.19 | 756→776 |
| Bool→JSON output, same JSON input | 17.86 | 24.16 | +6.31 | 643→776 |
| Scalar/Bool→JSON/JSON combined | 12.71 | 24.15 | +11.42 | 623→776 |

Per-pair warm deltas range 5.03–5.24µs for input, 5.93–6.44µs for output,
11.37–11.52µs combined. Allocated bytes/allocations for these comparisons
are 6,720/83→11,328/169, 7,424/148→11,328/169, and 2,816/62→11,328/169,
respectively. This isolates the extra **transport + conversion** work
once parsing and linking are removed; it does not claim that all this
time is spent inside a JSON codec.

The same-source **cold public** comparisons were dominated by ~0.65–1.0ms
fresh setup and between-run noise. Median paired deltas for the same three
contrasts were -27.09, +7.20 and -20.44µs with sign-changing pairs and very
wide ranges (e.g. combined -237.20 to +18.64µs). These do **not** demonstrate
that JSON is faster. The prepared contrasts are much better resolved, and
the same-source cold allocation differences independently track those seen
in prepared rows (the ~1.5MB source overhead is common to both paths).

### Isolated matched stages

Five 80ms samples (noninterleaved stage grid). Each stage calls actual
functions of the same prepared source. Input has already obtained the
argv list, so these exclude cli.Args list creation and Main dispatch. The
JSON Dumps benchmark compares encoded output only after stopping the timer.

| Stage | Median µs | B / alloc | Billed steps |
| --- | ---: | ---: | ---: |
| Literal typed input | 1.55 | 920 / 17 | 63 |
| Scalar input→typed | 1.98 | 432 / 8 | 101 |
| JSON input→typed (Loads + record/enum conversion) | 7.27 | 5,424 / 106 | 133 |
| Evaluate Step + invariant + typed outcome | 7.20 | 816 / 16 | 398 |
| Independent typed expected-outcome check | 1.71 | 960 / 18 | 76 |
| Typed outcome→Dict/enum labels | 3.59 | 2,240 / 20 | 108 |
| JSON Dumps prebuilt Dict | 2.28 | 1,248 / 2 | 21 |

The historical bare Loads row is 4.86µs, not the whole JSON input path.
The output phase includes more time in record-to-Dict conversion than
JSON serialization itself. Strict response validation works on an
encoded outcome; it is not just bare Go unmarshal.

### Host boundary

Same signed revision/old strict decoder. Five separate 100ms measurements
on the actual wire line. Exact values compared after timing. This is
independent of any future duplicate-key hardening of the experimental
decoder. FramedResponse iterates output lines and delegates to the existing
shape decoder, excluding Nutria invocation.

| Stage | Time | B / alloc |
| --- | ---: | ---: |
| Host request JSON marshal + string argument | 1.10µs | 960 / 5 |
| Host strict response decode | 19.85µs | 10,865 / 221 |
| Host framed response decode | 20.00µs | 11,121 / 223 |
| Capture one 460-byte write in fresh limited writer | 0.10µs | 528 / 2 |

The original full vs pre-encoded public run-only **experiment-package**
pair has a +38.25µs median paired delta (683.26→720.27µs; 11,736 additional
B and 227 allocs/op). Request string conversion and actual framed shape
validation directly explain a meaningful part of it; the rest is not
precisely attributed (fresh setup/GC fluctuations, differing output capture
and slicing/checking, different measured wrappers). No inference that
~17µs is one hidden function. In the compiler's separate prepared grid,
discard vs capture on original wire removes a ~480B/1-allocation buffer;
wall-clock differences are small/noisy. The public and test-only private
fresh variants are likewise not isolated option-check measurements.

## Conclusion / next experiment

The supposed ~240µs unidentified gap was mainly a comparison of different
sources and different wrappers, not an unexplained JSON codec bottleneck.
The original wire source costs ~176µs more to parse and ~30µs more to link
in stable alternating pairs. Same-source input/output transport differences
are only ~11µs warm even with identical invariants and exact typed comparison;
host shape validation adds ~20µs independently. A faster JSON decoder is
unlikely to solve the dominant fresh-call cost. First investigate reusable
prepared source **and immutable linked metadata**, fresh isolated machine
per run, exact boundary ownership and grant/budget/cancellation parity.
Then benchmark matched end-to-end calls including transport, not a raw
Step vs a full verifier. No API or optimization was introduced here.

## Reproduction

From repository root (regular build), using the historic signed revision and
these test files:

```sh
CGO_ENABLED=0 GOMAXPROCS=1 go test ./compiler -run '^TestMatchedEmbeddingParity$' -v
CGO_ENABLED=0 GOMAXPROCS=1 go test ./compiler -run '^$' -bench '^BenchmarkMatchedEmbedding$' -benchmem -benchtime=80ms -count=5 -cpu=1
python3 experiments/state-machine-verification/embedding-matched-pairs.py
CGO_ENABLED=0 GOMAXPROCS=1 go test ./experiments/state-machine-verification -run '^$' -bench '^BenchmarkMatchedHostBoundary$' -benchmem -benchtime=100ms -count=5 -cpu=1
```

[Raw five-sample grid](evidence/embedding-matched/grid.txt),
[paired raw rows](evidence/embedding-matched/pairs.txt),
[host stages](evidence/embedding-matched/host.txt),
[parity/step witness](evidence/embedding-matched/parity.txt).
The original fixture files are unchanged:
`cost-single.nutria.txt` SHA-256
`59734727d5c11024194bf42e420bb6753354f557656b10cee76bbd4feb952f6e`;
`wire.nutria` SHA-256
`7aa015855dad7974ea20e2e4233e4589d92ef14ca0fb461094227b2580f99005`;
`cost-input-1.json` SHA-256
`51431705aa8a7b024e71ff772c9c758ee799cdf9c54fb4eee68b4c1eda75263c`;
`cost-output-1.json` SHA-256
`98c92cf20d155576ab477f734d8b1b685ef6394d764d878c7b12edd6d94716cb`.
