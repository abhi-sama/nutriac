# ADR 0026: Canonical record declaration spelling

**Status:** Accepted (PR #73 merged; released in v0.49.0).

## Context

The short contextual declaration introducer `rec` is less immediately readable
than `record`. Renaming it must not break existing projects or turn either word
into a reserved identifier.

## Decision

Use `record` in new source and documentation. Keep `rec` as a deprecated
contextual alias, with no warning or removal deadline in this change. Both
spellings produce the same AST and runtime record type; neither changes the
lexer keyword set. The parser also recognizes both at the interactive prompt.
The existing method declaration syntax is unchanged.

The formatter uses the parser's declaration-head positions to migrate legacy
`rec` only. It canonicalizes the corresponding expected tokens before its
token preservation check. Ordinary identifiers, field names, comments and
string contents retain their spelling. This is a narrow, deliberate exception
to ADR 0014's raw token spelling preservation.

Editor highlighting recognizes the new spelling and the compatibility alias
only in declaration context. Examples teach the canonical spelling; pinned
benchmark inputs remain unchanged.

## Consequences

Existing programs continue to run. Formatting with a newer Nutria may produce
source that an older Nutria cannot parse. Projects using older pinned binaries
should upgrade before migrating their source.

No record storage, equality, contract, mutation, method, capability or effect
semantics change.
