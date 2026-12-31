# Data boundaries by runtime

## Standard build

| Need | Use | Failure behavior |
| --- | --- | --- |
| Bounded UTF-8 file | `text.TryLoad(path)` | Match the Result. Handle `not_found`, `io_error` and `invalid_utf8`. |
| Line traversal | `for item := text.TryLines(path)` | Match each item. A terminal error can follow several valid lines. Use `text.Lines` only for fail-fast handling. |
| JSON file | `json.TryLoad(path)` | Recover from `not_found`, `io_error` and `invalid_json`. Validate the decoded value separately. |
| JSON already in a String | `json.Loads(s)` | Malformed data stops the program. Verify the installed API before proposing a recoverable string parser. |
| Array from native stdin | `json.TryStdinItems("jobs[]")` | Missing fields can produce zero items. A wrong container yields `invalid_json_shape`. An early break leaves the tail unvalidated. |
| Stable JSON output | `json.Dumps(value)` | Project domain records and enums into compatible values. Object keys are sorted. Avoid cycles. |
| Create a new file | `text.TryCreate(path, contents)` | Match success and failure, including `already_exists`. No overwrite, append or directory creation in ordinary native scripts. |

Use `[]` alone for a top-level JSON array and `runs[].results[]` for nested arrays. This selector supports only field and array steps. It differs from JSONPath. Use the JSON stdin reader once, without mixing in text readers. Native stdin streaming is unavailable inside the test runner, REPL and browser playground on the reference build. Test transformations with ordinary values and the stdin boundary in a separate process.

Match `ok(value)` and `err(code, message)` exactly once each. Use `_` for an unused binding. A successful null is legitimate. Reserve `result.Value` for a known success and `result.Code` for a known failure. Invalid arguments, denied capabilities and exhausted resource budgets can bypass both arms with a fatal diagnostic.

## Host access

- Put runtime flags before the entry filename. Everything after it is a script argument, accessible through `cli.Args()` from `os/cli`.
- Use `--allow-read=inputs/events.json` or `--allow-create=out.json` for exact script-relative files. Native creation requires Linux or macOS and an existing parent. Use exact `--allow-net=HOST` for supported HTTPS GET, `--allow-env=NAME` for one variable and `--allow-clock` for wall time.
- Alternatively select one runner-owned version 1 policy through `--caps=policy.json`. Resolve the policy filename from the working directory and the data paths from the script directory. Do not mix policy and individual grants. Validate with `nutria check --caps=policy.json main.nutria`.
- Avoid expanding permissions to make an example pass. Keep real credentials and production paths out of fixtures. Go embedding uses explicit host options and the browser uses supplied virtual files. Verify each target separately. Capability checks alone cannot isolate hostile code.

Consult the matching [runtime limits](https://github.com/nutria-lang/nutriac/blob/v0.58.0/docs/language/runtime.md) and [effects](https://github.com/nutria-lang/nutriac/blob/v0.58.0/docs/language/effects.md).
