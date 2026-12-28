# ADR-0048: Compact match arms

**Status:** Proposed (#146)

## Decision

Add a contiguous `->` separator on the final pattern/guard line for a
single simple statement in value, tuple, guarded, enum, fallback and
Result arms. The statement starts on that line; normal expression
continuations are allowed. A newline, semicolon or closing match brace
terminates the arm. Declarations, blocks, nested control flow and bare
value expressions require existing syntax instead. Explicit returns and
loop control retain their existing rules. The formatter preserves the
author's choice of brace or arrow form.

The parser lowers either spelling to the same `[]ast.Stmt` body, with
existing block nesting and real source positions. There
is no new AST node, evaluation mode, VM instruction, implicit return,
capability or step charge. Both editor integrations recognize the arrow.

## Alternatives

An expression-valued match or arrow-plus-block body introduces separate
semantics or redundant spelling; neither is part of this proposal.
Indentation-defined arrow bodies are deliberately excluded. Existing
braced arms remain canonical and valid without migration.

## Validation

Compare output, exact billed work, diagnostics, source navigation,
ordinary benchmark workloads and paired block/arrow fixtures. Preserve
the existing frozen baselines and the separate accelerated 9% gate.
The signed initial prototype exceeded the regular ARM64 7.7% cap by
1,326 compressed bytes. The maintainer explicitly approved 7.8%
(780 basis points) for regular builds only on 2026-12-28. See the
[prototype measurements](../performance/compact-match-arms.md).
