# CLI workflow

The [quickstart](https://nutrialang.org/quickstart/) covers installing and
running Nutria. Each command has its own help: `nutria test --help`,
`nutria fmt --help`, `nutria inspect --help`, and `nutria doc --help`.
`nutria --version` (or `nutria -V`) prints the release version. Ordinary
local Go builds report `devel`.

## Checking code

Use `nutria check --tests main.nutria` on builds with the check command,
or the compatible `nutria --check --tests main.nutria` form. See the
[testing guide](testing.md) and [structured diagnostics](diagnostics.md).
Use `nutria inspect --format=json main.nutria` for source-only [effect inspection](effects.md).

## Formatting

Use `nutria fmt main.nutria` to preview the result and
`nutria fmt --write main.nutria` to write it. The formatter uses four spaces,
expands dense records and lists, and wraps long parenthesized Boolean chains
at operators. Short record updates, enums, numeric lists, and flat table
rows stay compact when short. It preserves authored blank lines, comments
and string spelling. The Playground, [VS Code](../../editors/vscode), Zed and Neovim also expose the formatter.

From a project root, `nutria fmt --recursive .` lists the files that would
change. Run `nutria fmt --recursive --write .` to apply those changes. It
walks regular `.nutria` files, skipping hidden entries and symlinks. It
checks up to 4,096 source files and 64 MiB of input and validates the whole
tree before making the first edit. Each file is replaced independently;
an I/O error during writing can leave earlier edits in place.

## Migrating legacy syntax

Nutria v0.49.0 prefers `record`, `fun Type::Method(self)` and `return`.
The prior declaration and return spellings still work. To migrate a project,
preview `nutria fmt --recursive .`, then apply
`nutria fmt --recursive --write .`. The formatter preserves comments, strings
and ordinary identifiers. The new reserved word `return` cannot be used as an
identifier; rename any such existing identifier before formatting.

## Interactive prompt

Run `nutria --repl` to try expressions and session-local functions, enums,
records, and record methods without creating a file. Incomplete input shows a continuation prompt. The REPL
shows bounded value previews as plain text;
explicit `Println` output is unchanged. See the [REPL guide](repl.md)
for supported input, terminal controls, and color settings.
