# ADR-0014: Parser-confirmed formatting with prefix sums

**Status:** Accepted

## Context

A formatter needs to improve dense source layout without changing a program's
meaning. Repeatedly scanning nested token ranges to compute display widths
can become quadratic and can move comments or meaningful newlines.

## Decision

Use lexer layout tokens and parser-confirmed delimiter roles and continuation
boundaries. Accumulate token widths and comment counts as prefix sums while
walking groups with a stack; width and comment queries are constant-time
subtractions. Insert breaks only at recognized boundaries for dense groups;
preserve user-authored multiline groups, comments and blank lines. Keep short
numeric lists recognizable inline. Re-lex and, for reflowed source, re-parse
the result to verify token spelling/order and syntax. Explicit grouped `let`
is preserved rather than synthesized.

## Alternatives considered

Regex formatting and repeated rescans of every nested group, or unconditional
one-item-per-line list formatting. Those approaches can obscure intent and
produce unstable layout.

## Consequences and evidence

Prefix sums make the width-check component linear in tokens; parser/re-lexer
work remains separate. Idempotence and example checks are the safety gate.
No isolated latency improvement was recorded for prefix sums alone.

## References

[Formatter reflow](../../internal/formatter/wrap.go), [formatter validation](../../internal/formatter/format.go),
[formatting PR #20](https://github.com/nutria-lang/nutriac/pull/20), [formatter tests](../../internal/formatter/format_test.go).
