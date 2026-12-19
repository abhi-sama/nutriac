# Timestamp handling with `datetime`

`datetime` is a pure standard-library package in native execution, Go
embedding, and the WebAssembly Playground. Results depend only on explicit
inputs and the time-zone database pinned by the Nutria build (currently
IANA 2026c), not on the current clock, environment variables, host zone data,
files, or network access. Keep the Nutria release with audit inputs if you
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

Timestamps are not records, cannot be constructed by scripts, and do not
have a type annotation or built-in equality/ordering operator. Use
`Compare` rather than `==`. Use explicit formatting before JSON encoding.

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
