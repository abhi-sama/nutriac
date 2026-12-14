# Run the sales report on your data

Use a built Nutria binary and this report directory. No Go installation is
needed once you have the binary. From the repository root, the default and
alternate input can be run without editing any code:

```sh
./nutria --allow-read=settings.json --allow-read=orders.json examples/sales_report/main.nutria
./nutria --allow-read=settings.json --allow-read=january.json examples/sales_report/main.nutria january.json
```

The second command writes exactly one JSON object to stdout:

```json
{"orders":2,"total_cents":4600}
```

Put a new UTF-8 JSON file under the report directory. It should contain
an array of objects with integer `cents` fields, for example
`[{"cents":1200},{"cents":3400}]`. Give its relative path after
`main.nutria` and quote filenames with spaces. Paths are relative to the
report directory, **not** the shell's working directory. Omitting the
filename uses `orders.json`. If `settings.json` is absent, the adjustment
is zero. If the file exists, it must supply an integer `adjustment_cents`.

Pass interpreter options before the script name. Arguments after it are
handed to the script.

## Save a report without overwriting on failure

On a missing or invalid input, or invalid settings, stdout is empty,
diagnostics go to stderr, and the exit status is nonzero. The shell
opens `> report.json` before Nutria runs, so direct redirection can erase
a previous report. From the repository root, use a temporary file in
the same directory and replace `report.json` only after Nutria succeeds:

```sh
(
    tmp=$(mktemp ./report.json.XXXXXX) || exit 1
    trap 'rm -f "$tmp"' 0
    ./nutria --diagnostic-format=json --allow-read=settings.json --allow-read=january.json examples/sales_report/main.nutria january.json > "$tmp" &&
        mv -f "$tmp" ./report.json
)
```

Replace `january.json` with your input path. On a failed run, the previous
report stays in place (or no report is created if there was none).
