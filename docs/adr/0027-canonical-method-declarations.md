# ADR 0027: Canonical fun-prefixed method declarations

**Status:** Accepted (PR #74 merged; released in v0.49.0).

## Context

Named free functions begin with `fun`, but record method declarations
previously began directly with the record name. This makes methods less
recognizable when scanning source.

## Decision

Use `fun Point::Sum(self) Int { ... }` as the canonical method declaration.
After consuming `fun`, the parser selects the existing method-declaration path
when an identifier is followed by `::`; otherwise it parses a free function.
Legacy `Point::Sum(self)` declarations remain accepted, with identical receiver,
arity, type-contract, effect and access rules. Calls continue to use
`point.Sum()`. Anonymous function syntax is unchanged.

The formatter inserts `fun` only at parser-confirmed legacy method receivers.
The expected token sequence explicitly accounts for this insertion, preserving
identifiers, comments, strings, and calls. The canonical shape appears in
examples, documentation, interactive submissions, editor hover signatures and
syntax highlighting. Older pinned benchmark sources are unchanged.

Regenerate the lexical Tree-sitter grammar with the existing generator version
and ABI 14, keeping compatibility with the editor CI's older parser runtime.

## Consequences

All named callable declarations can be recognized by their leading keyword.
Older programs remain valid, but formatting legacy source with a newer
compiler may require upgrading older Nutria binaries. No runtime dispatch,
value representation, mutability, resource-budget or language-keyword change.
