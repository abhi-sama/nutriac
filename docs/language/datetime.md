# Timestamps and elapsed time with `datetime`

Timestamp parsing, formatting, comparison, and elapsed arithmetic depend
only on explicit inputs and the time-zone database pinned by the Nutria
build (currently IANA 2026c). These operations do not read the current
clock, environment, host zone data, files, or network. Only `Now` reads
a clock, and it is denied unless the caller grants one. Keep the Nutria release with audit inputs if you
need to replay a decision under exactly the same rules.

Bare `import datetime` now resolves to the standard library, even if your
project has a local package at that path. Move a local package to a
different import path, such as `lib/datetime`, and update its imports.

| Function | Result |
| --- | --- |
| `datetime.Parse(text)` | Opaque, immutable Timestamp. Invalid input stops with `N3032`. |
| `datetime.TryParse(text)` | `ok(timestamp)` or `err(code, message)` for invalid or unsupported text. Programmer errors and execution limits remain fatal. |
| `datetime.Format(timestamp)` | Timestamp string retaining the input offset form, named zone or alias, and its critical marker. |
| `datetime.FormatUTC(timestamp)` | Equivalent UTC string ending in `Z`, with no named-zone suffix. |
| `datetime.Compare(a, b)` | `-1`, `0`, or `1` by instant, ignoring the zone and display offset. |
| `datetime.Between(start, end)` | Opaque, exact, signed Duration for the elapsed time from start to end. |
| `datetime.DurationParts(duration)` | Pair of Ints: whole seconds and nanosecond remainder. |
| `datetime.Now()` | Current wall-clock timestamp in UTC. Requires an explicit grant. |

Timestamps are opaque: scripts obtain them from `Parse`, the
`ok` arm of `TryParse`, or an explicitly granted `Now` call. They have no constructor, fields, or built-in
equality or ordering. Use `Compare` rather than `==`, and format
timestamps explicitly before JSON encoding.

## Type contracts

Use `datetime.Timestamp` on parameters, returns, and record fields. If
the module was imported as `dt`, use `dt.Timestamp` instead. Such
contracts require the actual opaque timestamp, not a String, a Result,
or a user-defined record named `Timestamp`.

```nutria
import datetime

record Waiver { expiresAt: datetime.Timestamp }

fun Expiry(waiver: Waiver) datetime.Timestamp {
    return waiver.expiresAt
}

fun IsActive(waiver: Waiver, now: datetime.Timestamp) Bool {
    return datetime.Compare(now, Expiry(waiver)) < 0
}
```

`nutria check` rejects provable mismatches, such as passing a string literal
or the Result from `TryParse` to a timestamp parameter. A successful
`Parse` call is known to return a timestamp; checking does not execute
the parser. The checker does not infer the type of the `ok` payload
from `TryParse`. Runtime contracts still check values the checker
cannot prove.

## Elapsed time

`Between(start, end)` subtracts instants, not local clock readings. It
accepts the full supported timestamp range at nanosecond precision.
Equal instants give zero even if they have different display offsets or
zones. A reversed interval yields the negative of the forward interval.
Across a daylight-saving change the elapsed time may differ from the
difference between local clock readings.

```nutria
let start = datetime.Parse("2026-07-01T12:00:00.250Z")
let end = datetime.Parse("2026-07-01T12:00:00Z")
let (wholeSeconds, nanosecondRemainder) =
    datetime.DurationParts(datetime.Between(start, end))
Println(wholeSeconds, nanosecondRemainder) // 0 -250000000
```

`DurationParts` returns whole seconds truncated toward zero and the
signed nanosecond remainder, whose magnitude is less than one billion.
For example, −1.25 seconds is `(-1, -250000000)`; neither part is a
floating-point number. A Duration has no constructor, implicit JSON
conversion, arithmetic, or comparison operators. Use the two parts
for a report and `datetime.Compare` on timestamps for deadline
decisions. This API does not read a clock, perform calendar arithmetic,
or expose rounded unit conversions.

## Reading the current time

`datetime.Now()` returns a UTC Timestamp, formatted with `Z` and no named
zone. Each call samples wall time. It may move backward if the system clock
is adjusted; it is not a monotonic timer.

- Native CLI: run `nutria --allow-clock main.nutria`, or use a version 1
  capabilities file with `"clock": {"read": true}`. Do not mix the two
  grant sources.
- Go embedding: set `RunOptions.Clock` to a trusted, nonblocking
  `func() time.Time`. Leave it nil to deny access; pass a fixed callback
  for deterministic host tests or replay. The interpreter drops any host
  time zone or monotonic component.
- The REPL, Nutria tests (including subprocess fixtures), and the
  Playground cannot access a live clock. A call without a clock fails
  with `N3033`. For deterministic Nutria tests, pass an evaluation
  timestamp into the logic instead of calling `Now` from that logic.

Read the clock once at the program boundary, then pass that same value
to the decision and the audit output. You can replay the decision later
using the recorded timestamp. See the [runnable example](../../examples/datetime_now/).

## Accepted subset

This package implements a strict subset of [RFC 9557][rfc] over an RFC 3339
timestamp: four-digit Gregorian date, time with seconds, and explicit
`Z` or numeric `±HH:MM` offset, optionally followed by one case-sensitive
IANA zone name in brackets. `[!Zone]` is allowed and preserved. Numeric
offsets must agree with the pinned zone at that instant, even without
`!`. `Z` and `-00:00` encode a UTC instant without asserting a local
offset; unlike `+00:00`, neither causes a zone offset consistency check.

Both occurrences of a repeated local time are accepted when the caller
provides the matching offset. A nonexistent local time is not shifted.
Unknown zone names are not guessed. Calendar tags, fixed-offset zone
suffixes, extra annotations, date-only values, and local date-times with
no offset are not supported. Fractional seconds have one to nine digits;
longer fractions are rejected, not rounded. Leap seconds are rejected,
not mapped to another instant. Input is limited to 256 bytes, with both
the input date and the equivalent UTC date in years 0000–9999. Leading
and trailing whitespace is not trimmed.

`Format` canonicalizes the separators to uppercase and removes trailing
zeros in the fraction. It retains the original numeric offset, `Z`, or
`-00:00`; it does not promise a byte-for-byte round trip. In particular,
`Format` on `Z[America/Los_Angeles]` preserves the zone suffix but does
not convert the displayed clock time to Los Angeles time.

Stable `TryParse` codes: `invalid_timestamp`, `timestamp_too_long`,
`timestamp_out_of_range`, `unsupported_precision`,
`unsupported_leap_second`, `unsupported_annotation`,
`unknown_time_zone`, `offset_zone_mismatch`.

## JSON file example

Read a waiver and a runner-supplied evaluation instant from JSON. Explicit
input makes the decision reproducible without a clock. Parse the strings,
compare instants, and format them explicitly before serializing the audit.
See the [runnable CI waiver](../../examples/datetime_waiver/). A malformed
timestamp fails the run, rather than being mistaken for an expired waiver.

[rfc]: https://www.rfc-editor.org/rfc/rfc9557.html
