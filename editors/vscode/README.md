# Nutria for VS Code

Language support for [Nutria](https://nutrialang.org/) using the same native
language server as the other supported editors.

## Installation

Build the extension from this directory with Node.js 24.6 or later:

```sh
npm ci --ignore-scripts
npm run package
```

In VS Code, open the Extensions view, select **Install from VSIX...** from
the menu, and select the generated `nutria-0.1.0.vsix`. Alternatively:

```sh
code --install-extension nutria-0.1.0.vsix
```

Install Nutria separately using the [quickstart](https://nutrialang.org/quickstart/).
If VS Code cannot find `nutria` on its PATH, set `nutria.server.path` in User
Settings to the absolute path of your executable. Open a trusted folder
containing your Nutria project. Run **Nutria: Restart Language Server** from
the Command Palette after changing the executable.

## Features

- Highlighting for `.nutria` and legacy `.nu` files, including current
  record methods, enum matches, compact arms, membership operators, and
  experimental typed JSON contracts.
- Bracket pairing, indentation and comment toggles.
- Native live diagnostics, documented completion and hover, signature help, go-to-definition and document
  formatting. The language server uses the nearest project entry point
  (`main.nutria` or `main.nu`).
- Syntax highlighting works without a compiler or in an untrusted workspace.
  The native server runs only for trusted filesystem folders, never executes
  guest scripts, and does not download a binary.

The installed executable determines which experimental features are accepted
by the checker. For example, to work on the opt-in typed JSON implementation,
build the compiler from the repository root:

```sh
go build -tags nutria_experimental_typed_json -o /tmp/nutria-typed ./cmd/nutria
```

Point `nutria.server.path` to that executable. Native language-server support
targets macOS and Linux; on Windows use a Linux remote/WSL workspace with
Nutria installed there. The extension does not provide a browser language
server. If another language owns `.nu`, use VS Code's language mode or file
associations to select Nutria.

Formatting on save is optional:

```json
{
  "[nutria]": {
    "editor.formatOnSave": true
  }
}
```

## Development

`npm test` checks the shared syntax fixtures using TextMate and Oniguruma,
then exercises the real Nutria language server. `npm run test:integration`
runs the extension in an isolated VS Code development host. Set
`VSCODE_EXECUTABLE_PATH` to use a locally installed VS Code, or let the test
download the pinned editor version. On headless Linux, use
`xvfb-run -a npm run test:integration`. Both test suites build the current
compiler unless `NUTRIA_TEST_BINARY` specifies an existing executable.
