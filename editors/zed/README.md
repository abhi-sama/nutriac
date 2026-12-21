# Nutria in Zed (development extension)

From a checked-out Nutria revision:

```sh
./editors/zed/prepare-dev.sh
```

The script builds `nutria` and prints an extension directory. In Zed,
run **zed: install dev extension** and select that directory. Keep the
directory and checkout while the extension is installed. The extension
uses Zed's local Rust/WASI build toolchain and loads the grammar from the
local checkout at its pinned commit; it does not need a registry release.
See [Zed's dev-extension guide](https://zed.dev/docs/extensions/developing-extensions)
for toolchain setup. The generated parser is committed; Node and the
Tree-sitter CLI are only needed to change it.

Put the built `nutria` on the PATH Zed sees or paste the JSON settings printed
to stderr. The binary path must end in /nutria, not just the directory:

```json
{
  "lsp": {
    "nutria": {
      "binary": {
        "path": "/absolute/extension/directory/nutria",
        "arguments": ["--lsp"]
      }
    }
  },
  "languages": {
    "Nutria": {
      "tab_size": 4,
      "formatter": "language_server",
      "format_on_save": "off",
      "remove_trailing_whitespace_on_save": false,
      "ensure_final_newline_on_save": false
    }
  }
}
```

Open the program directory as a Zed project, not just an imported source
file. The editor looks for the nearest ancestor `main.nutria` within
the open workspace. The CLI can check programs with a different entry
filename directly. Syntax highlighting uses the Tree-sitter grammar;
the lexical grammar recognizes contextual record, enum, test and match
syntax, including tuple patterns, guards, spread and exhaustive domains.
Live diagnostics use the same checker as `nutria --check` and can see
unsaved changes in open local imports. **Go to Definition** jumps to
functions (including local imported functions), local declarations,
record types, fields and methods, and enum variants when the source can
resolve them. **Hover** over a resolved Nutria function or record method
to see its signature and runtime contracts. Both respect unsaved edits and
avoid guessing at unknown receivers or unresolved names. Native standard
library functions have no source-backed definition or signature hover.
These features never execute the script.
In the command palette, run **editor: format** (Format Document) with a
Nutria file open. It formats the whole current buffer, including unsaved
changes, without saving it. Syntax errors leave it unchanged; unresolved
names and imports do not block formatting. The settings above keep Zed's
own whitespace cleanup out of the formatter path. Nutria uses four spaces
for indentation. To opt in to formatting on save, change the Nutria
`format_on_save` setting to `"on"`.

After updating an existing dev installation, prepare and install the updated
extension, apply the printed settings, and restart the language server.
**Autocomplete** suggests visible locals, parameters, functions and
declared record and enum names. Typing `.` after an import alias suggests
public functions and types (including native standard-library functions);
after a known record receiver it suggests fields and methods, and after a
resolved enum name it suggests variants. Record construction can suggest remaining
field names when the colon is present and the surrounding syntax is recoverable. Typing more narrows the list; you can also use
**editor: show completions**. Unsaved edits are used. Functions and methods
insert parentheses unless already present; a snippet-capable editor
places the cursor inside calls that take arguments. Native functions do
not provide arity metadata, so their completion uses a generic call
snippet. There are no guesses for dynamic members, shadowed aliases, or
code whose scope cannot be recovered. Format Selection and discovery of
unrelated entry packages are not supported.

See [Vim and Neovim support](../vim/README.md) for another editor using the
same language server.
