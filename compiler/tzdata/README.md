# Pinned zone rules

Nutria embeds IANA Time Zone Database 2026c as distributed in Go 1.27.4
(`$GOROOT/lib/time/zoneinfo.zip`; see `$GOROOT/lib/time/update.bash`).
The IANA database is public domain. Nutria preserves the compiled TZif bytes
and zone names, deduplicates byte-identical files and compresses the result.
The runtime does not consult the host time-zone database or network.

Rebuild using Python 3 and the pinned Go toolchain:

    python3 scripts/pack-datetime-zones.py "$(go env GOROOT)/lib/time/zoneinfo.zip" compiler/tzdata/2026c.gz

To update, verify the upstream version and archive digest, change the
generator pin and embedded filename, and rerun native/WASM transition and
binary-size tests. No host zone lookup is used as a fallback.
