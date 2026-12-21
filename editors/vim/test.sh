#!/bin/sh
# Tests require Vim, Neovim 0.9+, and a built Nutria executable.
set -eu
here=$(CDPATH='' cd -- "$(dirname -- "$0")" && pwd)
binary=$(command -v "$1")
fixture=$(mktemp -d /tmp/nutria-vim-test.XXXXXX)
trap 'rm -rf "$fixture"' EXIT
cp "$here/../fixtures/current-syntax.nutria" "$fixture/main.nutria"
"$binary" --check "$fixture/main.nutria"
"$binary" test "$fixture/main.nutria"

# Keep even editor caches and logs away from the user's configuration.
export XDG_CONFIG_HOME="$fixture/config"
export XDG_DATA_HOME="$fixture/data"
export XDG_STATE_HOME="$fixture/state"
export XDG_CACHE_HOME="$fixture/cache"
export NUTRIA_BINARY="$binary"
export NUTRIA_VIM="$here"
export NUTRIA_FIXTURE="$fixture/main.nutria"
export NUTRIA_TEST_ERRORS="$fixture/errors"
for editor in vim nvim; do
    if ! "$editor" -u NONE -i NONE -n -es -S "$here/test.vim"; then
        if [ -f "$NUTRIA_TEST_ERRORS" ]; then cat "$NUTRIA_TEST_ERRORS" >&2; fi
        exit 1
    fi
    printf 'PASS: %s filetype, highlight and ftplugin\n' "$editor"
done
nvim --headless -u NONE -i NONE -n -c 'lua dofile(vim.env.NUTRIA_VIM .. "/test-lsp.lua")'
printf '%s\n' 'PASS: Neovim native LSP member completion, definition, hover and unsaved diagnostics'
