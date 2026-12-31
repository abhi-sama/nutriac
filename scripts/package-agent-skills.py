#!/usr/bin/env python3
"""Build the portable regular Nutria skill catalog and deterministic ZIPs."""
import argparse
import hashlib
import json
from pathlib import Path
import re
import subprocess
import zipfile

ROOT = Path(__file__).resolve().parent.parent
SKILLS = ROOT / ".agents" / "skills"
NAMES = ("write-nutria", "test-nutria", "optimize-nutria", "nutria-io", "nutria-policy", "nutria-embed")
PROMPTS = {
    "write-nutria": "Implement a retry policy with explicit transitions.",
    "test-nutria": "Cover every finite state and event and capture exact failure replay.",
    "optimize-nutria": "Benchmark a List scan versus a Set index without losing duplicates.",
    "nutria-io": "Aggregate JSON from stdin without a partial summary on corruption.",
    "nutria-policy": "Reject stale approvals and blocking findings before proposing publication.",
    "nutria-embed": "Register a narrow Go host operation and test denial without writes.",
}
LICENSE = (ROOT / "LICENSE").read_bytes()


def skill_files(directory):
    files = []
    for path in sorted(directory.rglob("*")):
        if path.is_symlink():
            raise ValueError(f"symlink in skill: {path}")
        if path.is_file():
            if path.stat().st_size > 1024 * 1024:
                raise ValueError(f"oversized skill file: {path}")
            files.append((path.relative_to(directory).as_posix(), path.read_bytes()))
    return files


def frontmatter(directory):
    text = (directory / "SKILL.md").read_text(encoding="utf-8")
    if not text.startswith("---\n"):
        raise ValueError(f"missing YAML frontmatter in {directory}")
    header, separator, _ = text[4:].partition("\n---\n")
    if not separator:
        raise ValueError(f"unterminated frontmatter in {directory}")
    # The official catalog uses simple scalar-only fields.
    fields = {}
    for line in header.splitlines():
        key, sep, value = line.partition(": ")
        if not sep or key in fields:
            raise ValueError(f"invalid frontmatter in {directory}")
        fields[key] = value
    if fields.get("name") != directory.name or not re.fullmatch(r"[a-z0-9]+(?:-[a-z0-9]+)*", directory.name):
        raise ValueError(f"invalid name in {directory}")
    if not 1 <= len(fields.get("description", "")) <= 1024 or len(directory.name) > 64:
        raise ValueError(f"invalid description or name in {directory}")
    if fields.get("license") != "Apache-2.0" or not 1 <= len(fields.get("compatibility", "")) <= 500:
        raise ValueError(f"invalid license or compatibility in {directory}")
    return fields


def verify_links(directory, files):
    for name, data in files:
        if not name.endswith(".md"):
            continue
        # Markdown relative file references should survive installing only this skill.
        for href in re.findall(r"\]\(([^)]+)\)", data.decode("utf-8")):
            if "://" in href or href.startswith("#"):
                continue
            target = (directory / name).parent / href.split("#", 1)[0]
            resolved = target.resolve()
            if not resolved.is_relative_to(directory.resolve()) or not resolved.exists():
                raise ValueError(f"nonportable reference in {directory.name}/{name}: {href}")


def archive(path, entries):
    names = set()
    with zipfile.ZipFile(path, "w", compression=zipfile.ZIP_DEFLATED, compresslevel=9) as z:
        for name, data in sorted(entries):
            if name in names:
                raise ValueError(f"duplicate archive entry: {name}")
            names.add(name)
            info = zipfile.ZipInfo(name, date_time=(1980, 1, 1, 0, 0, 0))
            info.compress_type = zipfile.ZIP_DEFLATED
            info.external_attr = 0o100644 << 16
            z.writestr(info, data)
    return {"archive": path.name, "size_bytes": path.stat().st_size,
            "sha256": hashlib.sha256(path.read_bytes()).hexdigest()}


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("--out", type=Path, required=True)
    a = p.parse_args()
    out = a.out.resolve()
    if out.is_relative_to(ROOT):
        p.error("use an output directory outside the source checkout")
    out.mkdir(parents=True, exist_ok=True)
    revision = subprocess.check_output(["git", "rev-parse", "HEAD"], cwd=ROOT, text=True).strip()
    dirty = bool(subprocess.check_output(["git", "status", "--porcelain", "--untracked-files=normal"], cwd=ROOT, text=True))
    catalog = {"schema_version": 1, "source_revision": revision, "source_dirty": dirty,
               "profile": "regular", "tested_baseline": "v0.58.0", "skills": []}
    if {x.parent.name for x in SKILLS.glob("*/SKILL.md")} != set(NAMES):
        raise ValueError("unexpected skill catalog")
    full = []
    for name in NAMES:
        directory = SKILLS / name
        fields = frontmatter(directory)
        files = skill_files(directory)
        verify_links(directory, files)
        files.append(("LICENSE", LICENSE))
        result = archive(out / f"{name}.zip", [(f"{name}/{path}", data) for path, data in files])
        catalog["skills"].append({**fields, "example_prompt": PROMPTS[name], **result})
        full.extend((f"nutria-agent-skills/skills/{name}/{path}", data) for path, data in files)
    full.extend([
        ("nutria-agent-skills/LICENSE", LICENSE),
        ("nutria-agent-skills/README.md", b"# Nutria agent skills\n\nSix regular-build skills. Copy complete folders in skills/ into your project's .agents/skills/ directory. Run python3 verify.py --nutria /path/to/nutria to verify examples, optionally --go go for the Go host example. See https://github.com/nutria-lang/nutriac/tree/main/docs/agent-skills for usage; use the matching source revision recorded in catalog.json.\n"),
        ("nutria-agent-skills/verify.py", (ROOT / "scripts/verify-agent-skills.py").read_bytes()),
    ])
    # Include the source metadata, but not the full-archive digest in itself.
    full.append(("nutria-agent-skills/catalog.json", (json.dumps(catalog, indent=2) + "\n").encode()))
    catalog["bundle"] = archive(out / "nutria-agent-skills.zip", full)
    (out / "catalog.json").write_text(json.dumps(catalog, indent=2) + "\n", encoding="utf-8")
    rows = [*catalog["skills"], catalog["bundle"]]
    (out / "SHA256SUMS").write_text("".join(f'{x["sha256"]}  {x["archive"]}\n' for x in rows), encoding="utf-8")
    print(f"Packaged {len(rows)} archives at {revision} (dirty={dirty})")


if __name__ == "__main__":
    main()
