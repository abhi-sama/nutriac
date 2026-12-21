# Nutria for Vim and Neovim

This runtime directory is a dependency-free Vim plugin. It detects
`.nutria` files, supplies syntax highlighting and four-space indentation
defaults, and sets Nutria's comment syntax. The legacy `.nu` suffix is
intentionally not claimed (it is also used by Nushell).

## Install

Clone [Nutria](https://github.com/nutria-lang/nutriac), then add the plugin
directory to your Vim runtime path before enabling filetype detection:

```vim
" ~/.vimrc, or Neovim init.vim
set runtimepath^=/absolute/path/to/nutriac/editors/vim
filetype plugin on
syntax on
```

If you use Neovim's Lua configuration, the equivalent is:

```lua
vim.opt.runtimepath:prepend("/absolute/path/to/nutriac/editors/vim")
vim.cmd("filetype plugin on")
vim.cmd("syntax on")
```

These files also work with plugin managers that support a repository
subdirectory as the runtime path. Restart your editor or reopen the file
after updating the checkout.

## Neovim language server

Install the Nutria executable (see the [install guide](https://nutrialang.org/)),
then add this after setting the runtime path above, in Neovim 0.9 or newer:

```lua
require("nutria").setup()
```

This starts the shared `nutria --lsp` language server when opening a Nutria
file. Use an explicit executable if it is not on your editor's PATH:

```lua
require("nutria").setup({ binary = "/absolute/path/to/nutria" })
```

The nearest ancestor directory containing `main.nutria` is the workspace
root. Live diagnostics include unsaved local imports; format, completion,
definition and hover use the same server as Zed. Source files outside an
entry package still receive syntax highlighting, but no server attaches.

Neovim commands (normal mode):

```vim
:lua vim.lsp.buf.hover()
:lua vim.lsp.buf.definition()
:lua vim.lsp.buf.format()
:lua vim.diagnostic.open_float()
```

Use your normal LSP completion mechanism (e.g. `<C-x><C-o>` in insert
mode). This plugin does not change key bindings or format on save.

Classic Vim supplies syntax and editing defaults; for diagnostics and
navigation, configure an LSP client of your choice with command
`nutria --lsp`, filetype `nutria`, and the nearest `main.nutria` root.
No code is executed by the language server.

## Test locally

From the repository root, with Vim and Neovim installed:

```sh
go build -o /tmp/nutria ./cmd/nutria
sh editors/vim/test.sh /tmp/nutria
```

The tests run headless and use an isolated temporary project and buffer
contents; they do not modify your editor configuration.
