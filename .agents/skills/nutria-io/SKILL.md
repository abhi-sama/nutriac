---
name: nutria-io
description: Implement Nutria CLI input and output, file grants, capabilities, streaming text and JSON, enc/json decoding, Result handling and native create-only output. Use for .nutria readers, validators, reports, malformed data, permission failures and unexpected partial output.
license: Apache-2.0
compatibility: Nutria regular CLI v0.58.0 or later; confirm installed APIs before use.
---

# Handle Nutria input and output

1. Identify the data source, trust boundary, accepted shape, size, ordering, error policy and whether partial output is allowed. Keep parsing separate from validation and computation. Decide how to treat a missing field, explicit null, empty text, false and zero.
2. Check the target with `nutria --version`, `nutria doc enc/json` and `nutria doc io/text`. Confirm exports with `nutria doc --format=json package.Function`. This skill targets the regular build only. Missing metadata or inspection uncertainty never grants authority. Consult [API choices and host grants](references/boundaries.md) for the target runtime.
3. Use `json.TryLoad(path)` for a recoverable JSON file read. Match the Result once. Validate the outer kind, then check key presence before indexing and validate each nested value. Return a meaningful `result.Failure(code, message)` or forward the original failed Result. Keep CLI exit policy in Main.
4. For large line-oriented or array input, process one item at a time. Separate a valid prefix from a valid document. Consume through EOF before publishing a complete summary. Propagate terminal errors. Avoid retaining all rows unless the output requires them.
5. Inspect with `nutria inspect --format=json main.nutria`. Review possible effects and unresolved calls. Grant only the exact required paths, hosts or names using a trusted policy or individual flags. Inspection cannot grant access or guarantee a successful run.
6. Format, check with `--tests`, run fixture tests and exercise actual input. Include denied access, malformed data and trailing corruption. Check the exit code and both output streams. Keep sensitive contents out of error messages.

## Run the examples

From this skill directory, try the [quota reader](assets/report/main.nutria), [test manifest](assets/report/.nutria-tests.json) and [exact read policy](assets/report/read.json).

```sh
nutria check --tests --caps=assets/report/read.json assets/report/main.nutria
nutria test assets/report/main.nutria
nutria --caps=assets/report/read.json assets/report/main.nutria
```

Expect `{"remaining":0}`. Running without the policy should fail. Tests see fixture copies independently of native runtime grants.

Exercise [stdin aggregation](assets/stream/main.nutria) separately. The first command prints 2. The second must exit unsuccessfully without printing a count.

```sh
printf '%s' '{"jobs":[1,2]}' | nutria assets/stream/main.nutria
printf '%s' '{"jobs":[1,2]} trailing' | nutria assets/stream/main.nutria
```
