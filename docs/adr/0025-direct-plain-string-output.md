# ADR 0025: Write plain top-level strings directly

**Status:** Proposed, measured locally against main e915424.

## Context

The display renderer created a strings.Builder and copied every plain
top-level string, even though its bytes are already the desired output.
Printing-heavy applications pay this allocation on every string.

## Decision

For an unquoted top-level string, charge the original step, enforce the
existing single-value and cumulative output limits, and pass the string
directly to the same writer helper used by the general renderer. Empty
strings still invoke the writer; short writes, writer errors and partial
byte accounting are unchanged. Quoted output and nested values keep the
general renderer. No change to REPL display, text encoding or public API.

## Evidence

Apple M1, Go 1.27.4, pure Go, GOMAXPROCS=1; five randomized matched rounds.
For a 128-row fractal, this change alone improved median time from 3.568
to 3.084 ms (1.16× paired), reducing allocations from 8,777 to 266 and
allocated bytes from 146,616 to 70,584. The expression and output changes
together measured 2.824 ms (1.26× paired) with identical 102,464 steps
and byte-exact output. A buffered short plain string measured 3.50×,
and a 48 KiB string 7.56×, removing the one builder-copy allocation.
Quoted and nested-output controls are unchanged within timing noise.
Go 1.21.13 likewise removed 8,511 fractal allocations and improved
paired timing by 1.19×.

Tests cover writer interfaces with complete/short/error writes including
empty strings, Unicode and quoted values, both output limits, exact
billed steps, and nested rendering. No capability or runtime budget
relaxation is involved.
