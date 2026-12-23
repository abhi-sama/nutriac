# Nutria interactive prompt

Run `nutria --repl` to try expressions without creating a program:

```text
nutria> let price = 12
nutria> price * 3
36
nutria> price = 7
nutria> import collections/list
nutria> list.Slice([10, 20, 30], 0, 2)
[10, 20]
nutria> :quit
```

In an interactive terminal, enter one expression, assignment, declaration,
standard-library import, named function, enum, record, or record method at
a time. Enter runs complete input and shows a `...` continuation prompt
when the parser expects more.
For example:

```text
nutria> fun FullName(first: String, last: String) String {
...     return first + " " + last
... }
nutria> FullName("Ada", "Lovelace")
"Ada Lovelace"
```

Functions can call themselves and previously defined functions. They can
use standard-library imports, but cannot read variables in the prompt
frame unless passed as arguments. A definition is checked before it becomes
visible. Session enums and records follow ordinary language rules and can
be used as field, parameter, and return contracts. Duplicate names and
required record-field cycles are rejected. Declare contract types before
using them. Define a record before its methods. Methods retain the
ordinary explicit `self` receiver and cannot replace existing members.

```text
nutria> enum Phase { Ready, Done }
nutria> record Job { phase: Phase, retries: Int }
nutria> fun Job::PhaseNow(self) Phase {
...     return self.phase
... }
nutria> let job = Job { phase: Phase.Ready, retries: 0 }
nutria> job.PhaseNow()
Phase.Ready
```

The session retains up to 128 definitions and 256 KiB of definition source,
with at most 64 KiB per submission.

Bindings live in the session; earlier inputs never rerun.
Bare expressions display their values, while assignments and imports are
quiet. Expression previews appear as plain text on their own line.
`Print("")` stays silent; a bare `null` still displays as `null`. The
terminal colors only the prompt, using the existing
`--color=auto|always|never` setting. In automatic mode, `NO_COLOR` or
`TERM=dumb` disables color. Redirected output gets no prompt, even with
`--color=always`. Strings are quoted and short collections stay on one
line. Previews show at most 12 entries per collection, four nested levels
of items, and 64 visited values overall. Long strings and omitted entries
use `...`; circular references use `<cycle>`. These markers describe the
preview, not changes to the value. Results show their status (and an error
code when present); previewing one does not execute a `match` arm.

An ordinary error returns to the prompt with the input highlighted;
effects that already happened before a runtime error are not undone. Use
`:quit` or EOF to exit. In a macOS or Linux terminal, Ctrl-C cancels the
whole unfinished submission without clearing the session. Left and Right
move within the current input; Backspace and Delete edit at the cursor.
Lines already entered at a continuation prompt are not reopened for editing.
In a terminal with bracketed paste, even a pasted trailing newline stays
in the current input until you press Enter. A paste must contain only one REPL submission.
Terminals without bracketed paste cannot distinguish pasted newlines from
Enter; use a file for multi-line paste there. With `TERM=dumb`, the editor
sticks to appending text and erasing at the end. No history is saved. Standard-library file reads
are confined to the directory where the REPL starts. Each input is bounded;
if retained values exceed the session budget, start a new session.
Piped input keeps the single-line grammar and full value display within the
normal output limits; it does not accept session definitions.
`--diagnostic-format=json` gives the same structured errors as script mode.
