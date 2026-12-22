# ADR-0019: Share checker facts across editor integrations

**Status:** Accepted (PR #53; merged). Included in v0.47.0.

**Source:** Editor experience implementation on the `feature/editor-experience` branch.

## Context

Zed could diagnose recent Nutria constructs using the existing checker, but
completion and navigation were limited to local bindings and functions.
Its lexical grammar also lagged behind language syntax. A Vim user needs
usable highlighting without having to install a second compiler.

## Decision

Keep highlighting and semantic editor operations separate:

- Use lightweight, tolerant syntax highlighting in the editor. Tree-sitter
  serves Zed; Vim's syntax and filetype facilities support Vim and Neovim.
- Serve diagnostics, formatting, completion, definition and hover through
  the same `nutria --lsp` process in LSP-capable editors.
- Resolve members using the existing checker's nominal record facts and
  enum identities, and discover standard-library functions from the
  actual imported module's exports. Respect scope and visibility. An
  unresolved or ambiguous receiver does not warrant a guessed member.
- Keep source overlays authoritative for open buffers; never run the user's
  program for an editor query.

Exercise the two highlighting implementations and the native Neovim client
in CI, along with the existing language server protocol tests.

## Alternatives considered

A separate editor-specific type system would duplicate language semantics and
drift from the checker. Deriving member suggestions from name spelling or
all records in scope is simple but produces misleading edits. Requiring
Tree-sitter for Vim would make basic syntax highlighting unnecessarily depend
on a compiled grammar.

## Consequences and evidence

Predictable suggestions are preferable to speculative ones. Dynamic receivers
remain unsupported unless the checker can prove their record identity.
Editor assets are separate from the native runtime; semantic improvements
must still fit the same compressed release-size limit. The editor test
toolchain is not a dependency of Nutria itself.

## References

- [Conservative kind proofs](0009-conservative-kind-proofs.md)
- [Fixed release size gate](0015-fixed-release-size-gate.md)
- [Language server](../../internal/lsp)
- [Completion](../../compiler/completion.go) and [definition queries](../../compiler/definition.go)
- [Zed](../../editors/zed) and [Vim/Neovim](../../editors/vim)
