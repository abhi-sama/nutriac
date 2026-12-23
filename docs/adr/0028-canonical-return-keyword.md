# ADR 0028: Canonical explicit return keyword

**Status:** Accepted (PR #75 merged; released in v0.49.0).

## Context

Nutria is statement-oriented. The abbreviated `ret` is less familiar than
`return`, while implicit tail-expression returns would change the meaning of
existing expression statements, including those that must not discard Results.

## Decision

Reserve `return` globally as the canonical explicit return keyword. Retain
`ret` as a deprecated reserved alias. There is no implicit return of the last
expression. A bare return or ordinary fallthrough yields null, subject to the
existing entry, test and return-contract rules.

Both spellings enter the existing return dispatch, preserving all effects,
steps, control flow and contracts. Retain the original keyword spelling in the
existing AST statement metadata to highlight the entire source keyword on
diagnostics, without adding a field to each statement.

The formatter canonicalizes legacy return tokens after parsing; its expected
token stream accounts for each intentional replacement. Together with ADRs
0026 and 0027, this lets the current formatter migrate all three legacy forms
in one pass, preserving comments, raw strings, identifiers and call sites.
Current examples and documentation use canonical spelling; historical and
pinned benchmark sources remain unchanged.

## Consequences

Programs using `ret` still work. A previous identifier named `return` is no
longer valid and must be renamed by the author; guessing whether a call or
return was intended would be unsafe. Run `nutria fmt --recursive .` to preview
migration, then `nutria fmt --recursive --write .` to apply it. Upgrade older
pinned Nutria binaries before writing newly formatted source.
