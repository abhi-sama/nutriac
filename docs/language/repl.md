# Nutria interactive prompt

Run `nutria --repl` to try expressions without creating a program:

```text
nutria> let price = 12
nutria> price * 3
=> 36
nutria> price = 7
nutria> import collections/list
nutria> list.Slice([10, 20, 30], 0, 2)
=> [10, 20]
nutria> :quit
```

Enter one expression, assignment, declaration, or standard-library import
per line. Names live in the current session; earlier inputs never rerun.
Bare expressions display their values, while assignments and imports are
quiet. In a terminal, previews start with `=>`; output from `Print` and
`Println` does not. `Print("")` stays silent; a bare `null` still previews as
`=> null`. The terminal colors the prompt and preview marker cyan, using
the existing `--color=auto|always|never` setting. In automatic mode,
`NO_COLOR` or `TERM=dumb` disables color. Redirected output gets no
REPL markers, even with `--color=always`. Strings are quoted and short collections stay on one
line. Previews show at most 12 entries per collection, four nested levels
of items, and 64 visited values overall. Long strings and omitted entries
use `...`; circular references use `<cycle>`. These markers describe the
preview, not changes to the value. Results show their status (and an error
code when present); previewing one does not execute a `match` arm.

An ordinary error returns to the prompt with the input highlighted;
effects that already happened before a runtime error are not undone. Use
`:quit` or EOF to exit. In a macOS or Linux terminal, Ctrl-C cancels the
current input without clearing session variables. A one-line paste can use
the full 64 KiB input limit. No history is saved. Standard-library file reads
are confined to the directory where the REPL starts. Each input is bounded;
if retained values exceed the session budget, start a new session.
Piped input omits prompts and uses the full value display within the normal
output limits. `--diagnostic-format=json` gives the same
structured errors as script mode.
