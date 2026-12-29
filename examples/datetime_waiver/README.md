# Compare a waiver expiry with a supplied timestamp

[Run the datetime waiver in the Playground](https://play.nutrialang.org/?example=datetime_waiver). Try changing the evaluation time in `job.json` to a second before the expiry to see the decision change.

The CI runner supplies two exact-file JSON inputs. `waiver.json` includes
a named time zone, and `job.json` supplies the instant at which to evaluate
the waiver. The example emits one JSON audit record. At the exact expiry
instant, the waiver is expired. An invalid timestamp fails the script
instead of producing a policy outcome.

Run from the repository root:

~~~sh
nutria --capabilities=examples/datetime_waiver/capabilities.json examples/datetime_waiver/main.nutria
nutria test examples/datetime_waiver/main.nutria
~~~

Expected stdout from the first command:

~~~json
{"decision":"expired","evaluated_at":"2026-07-01T16:00:00Z","expires_at":"2026-07-01T09:00:00-07:00[America/Los_Angeles]"}
~~~

To publish a single audit file, have the runner write to a temporary file
and move it into place only after success. This example writes to stdout;
Linux/macOS scripts that call `text.TryCreate` may instead be granted exact
new-file creation via `--allow-create` or `fs.create`:

~~~sh
tmp=$(mktemp ./audit.json.XXXXXX) || exit 1
if nutria --capabilities=examples/datetime_waiver/capabilities.json \
    examples/datetime_waiver/main.nutria >"$tmp"; then
    mv -f "$tmp" ./audit.json
else
    rc=$?
    rm -f "$tmp"
    exit "$rc"
fi
~~~

See the [datetime reference](../../docs/language/datetime.md) for the exact
timestamp subset and stable parse errors.
