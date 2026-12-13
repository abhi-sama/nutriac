# Internal CI findings reporter experiment

This nested Go module uses the LangChainGo executor and embedded Nutria.
It does not add a dependency to the interpreter, CLI, or Playground.
It uses only built-in synthetic fixtures and does not run a scanner.

From this directory, with Go 1.26 or later:

```sh
go test ./...
go run .
```

The first command tests the tool and executor; the second runs two offline
trials. The first run receives a scripted syntax error, then submits a
corrected report program. The second changes the question without changing
the tool. Both compare the report's exact counts with an independent Go
implementation and are also covered by hard-coded golden counts:

- New `error` findings in changed files, by rule: `R-A=2`, `R-B=1`.
- Findings in the current scan absent from the baseline by synthetic
  fingerprint, by directory: `api=2`, `docs=1`, `worker=2`.

The offline trials exercise the real executor with canned model responses.
They do not measure whether a model can write the programs. Once you have
an OpenAI API key in your environment, opt in to a live run with a model
you can access:

```sh
go run . -live-model YOUR_MODEL_ID
```

This sends the questions, fixture schema and bounded tool observations to
the configured provider, not raw SARIF. The host reads no user SARIF files.
A live trial prints exact-match results, attempts, observed token usage
when available, interpreter time and total wall time. For a useful model
evaluation, repeat both questions and add held-out fixture variations; do
not confuse the canned repair with live repair efficacy.

## Grants and failure handling

- The agent gets exactly one tool, `run_report`: source and arguments only.
  The file-only Go profile exposes three named fixture files. It grants no
  ambient files, shell, environment, or networking in Nutria.
- The executor allows three planning turns total; the Go tool independently
  permits two submissions in each trial. The run has a cooperative deadline
  and Nutria's step limit. Go also bounds arguments and output with the
  tool request and report byte caps, in addition to Nutria's own limits.
- Each attempt has its own create-only store with exactly one allowed name,
  `summary.json`. A file published before cancellation remains in the host
  attempt record but is never released as a validated result. Missing
  inputs, syntax and certain source diagnostics can be returned as small
  repairable observations. Policy violations and cancellation stop the
  executor. Missing and out-of-grant filenames are deliberately not
  distinguishable through this fixture projection.
- Only a successful tool run with an acceptable count-map shape can become
  the reported result. The agent's final prose is ignored. Shape validation
  does not prove the numbers are correct; the separate Go comparison does.
- This is an internal, in-process experiment, not a tenant isolation
  boundary or a production SARIF processor. Keeping these fixtures small
  avoids changing the interpreter's existing bulk JSON limit.

LangChainGo is pinned in this module. No API key or live request is used by
the offline demo or tests; installing Go dependencies may require internet.
