#!/usr/bin/env python3
"""Fetch and normalize extra Clash rule providers into lists for merge/main.go.

MRS files are converted with mihomo's `convert-ruleset` (it understands the
Loyalsoldier/Mihomo MRS layout). YAML/text rule providers are parsed directly;
only domain/IP/port rules are supported, same as merge/main.go.
"""
import argparse
import json
import shutil
import subprocess
import sys
import tempfile
import urllib.request
from pathlib import Path

UA = "dae-dat-builder/1.0"


def fail(msg):
    print(f"error: {msg}", file=sys.stderr)
    raise SystemExit(1)


def fetch(url, dest):
    last = None
    for attempt in range(1, 4):
        try:
            req = urllib.request.Request(url, headers={"User-Agent": UA})
            with urllib.request.urlopen(req, timeout=60) as r:
                data = r.read()
            dest.write_bytes(data)
            print(f"  fetched {url} ({len(data)} bytes)")
            return
        except Exception as e:
            last = e
            print(f"  fetch attempt {attempt}/3 failed: {e}", file=sys.stderr)
            import time
            time.sleep(2 * attempt)
    fail(f"could not fetch {url}: {last}")


def normalize_mrs(url, behavior, mihomo, work):
    src = work / "input.mrs"
    dst = work / "output.txt"
    fetch(url, src)
    cmd = [mihomo, "convert-ruleset", behavior, "mrs", str(src), str(dst)]
    print("  " + " ".join(cmd))
    p = subprocess.run(cmd, capture_output=True, text=True)
    if p.returncode != 0:
        fail(f"mihomo convert-ruleset failed for {url}:\n{p.stderr}\n{p.stdout}")
    return parse_rules(dst.read_text(errors="replace"), source=url)


def normalize_yaml(text, source):
    return parse_rules(text, source=source)


def parse_rules(text, source):
    out = []
    unsupported = []
    for raw in text.splitlines():
        line = raw.strip()
        if not line or line.startswith("#"):
            continue
        if line.startswith("payload:"):
            continue
        if line.startswith("- "):
            line = line[2:].strip()
        if not line or line.startswith("payload:"):
            continue
        # mihomo convert-ruleset emits bare domain/CDR lines for MRS inputs.
        if line.startswith("+."):
            out.append(("DOMAIN-SUFFIX", line[2:]))
            continue
        try:
            import ipaddress
            ipaddress.ip_network(line, strict=False)
            out.append(("IP-CIDR", line))
            continue
        except ValueError:
            pass
        if "," not in line:
            # mihomo convert-ruleset emits bare domain lines for MRS inputs.
            if "." in line and " " not in line:
                out.append(("DOMAIN", line))
            else:
                unsupported.append(line)
            continue
        # Inline comments are not used by these generated lists, but strip a
        # trailing " # ..." if present.
        if " #" in line:
            line = line.split(" #", 1)[0].strip()
        parts = [p.strip() for p in line.split(",")]
        if len(parts) < 2:
            unsupported.append(line)
            continue
        kind = parts[0].upper()
        value = parts[1]
        if kind == "DOMAIN":
            out.append(("DOMAIN", value))
        elif kind == "DOMAIN-SUFFIX":
            out.append(("DOMAIN-SUFFIX", value))
        elif kind == "DOMAIN-KEYWORD":
            out.append(("DOMAIN-KEYWORD", value))
        elif kind == "DOMAIN-WILDCARD":
            # mihomo wildcard is not a plain suffix; these rule providers do
            # not use it, but don't silently change semantics.
            unsupported.append(line)
        elif kind in ("IP-CIDR", "IP-CIDR6"):
            out.append((kind, value))
        elif kind in ("SRC-PORT", "DST-PORT"):
            out.append((kind, value))
        elif kind == "IP-ASN":
            unsupported.append(line)
        else:
            unsupported.append(line)
    if unsupported:
        print(f"  warning: {source}: skipped {len(unsupported)} unsupported rule(s)", file=sys.stderr)
        for line in unsupported[:5]:
            print(f"    {line}", file=sys.stderr)
        if len(unsupported) > 5:
            print(f"    ... ({len(unsupported) - 5} more)", file=sys.stderr)
    return out


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--manifest", required=True)
    ap.add_argument("--out", required=True)
    ap.add_argument("--mihomo", default="mihomo")
    args = ap.parse_args()

    manifest = json.loads(Path(args.manifest).read_text())
    if not isinstance(manifest, list):
        fail("manifest must be a JSON array")

    outdir = Path(args.out)
    outdir.mkdir(parents=True, exist_ok=True)

    # Group entries by code, preserving manifest order.
    grouped = {}
    for entry in manifest:
        code = entry["code"]
        grouped.setdefault(code, []).append(entry)

    with tempfile.TemporaryDirectory(prefix="extra-rules-") as tmp:
        work = Path(tmp)
        for code, entries in grouped.items():
            print(f"== {code} ({len(entries)} source(s))")
            rules = []
            for i, entry in enumerate(entries):
                fmt = entry.get("format", "yaml").lower()
                behavior = entry.get("behavior", "mixed")
                source_work = work / f"{code}-{i}"
                source_work.mkdir()
                if fmt == "mrs":
                    rules.extend(normalize_mrs(entry["url"], behavior, args.mihomo, source_work))
                elif fmt in ("yaml", "text"):
                    raw = work / f"{code}-{i}.input"
                    fetch(entry["url"], raw)
                    rules.extend(normalize_yaml(raw.read_text(errors="replace"), entry["url"]))
                else:
                    fail(f"unsupported format {fmt!r} for {entry['url']}")

            # Deduplicate while preserving order.
            seen = set()
            unique = []
            for kind, value in rules:
                key = (kind, value.lower())
                if key in seen:
                    continue
                seen.add(key)
                unique.append((kind, value))

            if not unique:
                fail(f"{code}: no usable rules")

            list_path = outdir / f"{code}.list"
            lines = [f"{kind},{value}" for kind, value in unique]
            list_path.write_text("\n".join(lines) + "\n")
            print(f"  wrote {list_path.name}: {len(lines)} rules")


if __name__ == "__main__":
    main()