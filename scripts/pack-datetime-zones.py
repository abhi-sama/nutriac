#!/usr/bin/env python3
"""Repack the release toolchain's IANA TZif files without changing their data."""
import gzip
import hashlib
import io
from pathlib import Path
import struct
import sys
import zipfile

EXPECTED = "b2d18a7c8fa8142097a48c99609fb3c92db5ee98bc740294e57eab8ae9f94779"

if len(sys.argv) != 3:
    raise SystemExit("usage: pack-datetime-zones.py GO_ZONEINFO_ZIP OUTPUT")
source = Path(sys.argv[1]).read_bytes()
if hashlib.sha256(source).hexdigest() != EXPECTED:
    raise SystemExit("zoneinfo.zip does not match the pinned source SHA-256")
data_ids = {}
names = []
with zipfile.ZipFile(io.BytesIO(source)) as archive:
    for name in sorted(archive.namelist()):
        data = archive.read(name)
        if not data.startswith(b"TZif"):
            raise SystemExit(f"non-TZif entry: {name}")
        index = data_ids.setdefault(data, len(data_ids))
        names.append((name.encode("ascii"), index))
payload = bytearray(b"NTZ1")
payload += struct.pack(">HH", len(data_ids), len(names))
for data in data_ids:
    payload += struct.pack(">H", len(data))
    payload += data
for name, index in names:
    payload += struct.pack(">BH", len(name), index)
    payload += name
with Path(sys.argv[2]).open("wb") as out:
    with gzip.GzipFile(filename="", fileobj=out, mode="wb", mtime=0) as compressed:
        compressed.write(payload)
print(f"{len(names)} names, {len(data_ids)} distinct zone files")
