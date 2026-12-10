#!/usr/bin/env python3
"""
Offline verifier for scripts/boundaries/spot-check.tsv (feature-continental-
coverage task 4.4). Stdlib only; run with `python -I`.

The fixture's expected names are claims about an independent source, ISO
3166-2, as published by Debian iso-codes at a pinned commit. This re-derives
every claim and exits 1 on any that does not hold:

  1. the ISO file is exactly the pinned one (SHA-256 below);
  2. every adm1 or coverage row names an ISO 3166-2 code of its own country,
     and its expected_name is that code's ISO name, byte for byte;
  3. every enabled adm1 manifest country has exactly one adm1 or coverage
     row, and no such row names a country that is not one; override rows
     (a point inside a unit the manifest renames, added 2026-12-10) are
     checked like adm1 rows but not counted here;
  4. with --cache-dir (the survey's download cache), each country's member is
     read from its cached archive, checked against the manifest's
     member_sha256, renamed with its name_overrides, and the row's point must
     fall in the HDX unit named expected_name or an alias; every alias must be
     a unit name of that country. For a coverage row (the HDX ADM1 level is not
     ISO's level) the unit must be an alias: the row checks where the point
     falls, not an ISO name.

    curl -o iso_3166-2.json https://salsa.debian.org/iso-codes-team/iso-codes/-/raw/1880312d69497c24bcad8c7792e468c7d3945b6d/data/iso_3166-2.json
    python -I scripts/boundaries/verify_spot_check.py --iso-3166-2 iso_3166-2.json [--cache-dir <survey cache>]
"""

from __future__ import annotations

import argparse
import csv
import hashlib
import io
import json
import sys
import zipfile
from pathlib import Path

REPO_ROOT = Path(__file__).resolve().parents[2]
DEFAULT_FIXTURE = REPO_ROOT / "scripts" / "boundaries" / "spot-check.tsv"
DEFAULT_MANIFEST = REPO_ROOT / "api" / "internal" / "boundaries" / "manifest.json"

ISO_CODES_COMMIT = "1880312d69497c24bcad8c7792e468c7d3945b6d"  # iso-codes main, 2026-11-28
ISO_FILE_URL = f"https://salsa.debian.org/iso-codes-team/iso-codes/-/raw/{ISO_CODES_COMMIT}/data/iso_3166-2.json"
ISO_FILE_SHA256 = "78c90ef7fc25b5c2631aac5f089bc9ff6ec22c025c05b6ddbc087a1f1be2e46a"

CHECKED_KINDS = ("adm1", "coverage", "override")
# The kinds counted for "exactly one row per enabled country".
COUNTED_KINDS = ("adm1", "coverage")


def read_fixture(path: Path) -> list[dict]:
    rows = []
    with path.open(encoding="utf-8", newline="") as fh:
        lines = [l for l in fh if not l.startswith("#")]
    for r in csv.DictReader(lines, delimiter="\t"):
        r["aliases"] = [a for a in (r.get("aliases") or "").split("|") if a]
        rows.append(r)
    return rows


def check_iso_file(data: bytes) -> list[str]:
    got = hashlib.sha256(data).hexdigest()
    if got != ISO_FILE_SHA256:
        return [f"ISO file SHA-256 {got} is not the pinned {ISO_FILE_SHA256} ({ISO_FILE_URL})"]
    return []


def check_iso_claims(rows: list[dict], iso: dict) -> list[str]:
    subs = {s["code"]: s for s in iso["3166-2"]}
    problems = []
    for r in rows:
        if r["kind"] not in CHECKED_KINDS:
            continue
        s = subs.get(r["iso_3166_2"])
        if s is None:
            problems.append(f"{r['code']} {r['place']}: {r['iso_3166_2']} is not an ISO 3166-2 code")
            continue
        if r["iso_3166_2"].split("-")[0] != r["code"]:
            problems.append(f"{r['code']} {r['place']}: {r['iso_3166_2']} belongs to another country")
        if s["name"] != r["expected_name"]:
            problems.append(f"{r['code']} {r['place']}: expected_name {r['expected_name']!r} is not ISO's "
                            f"{s['name']!r} for {r['iso_3166_2']}")
    return problems


def check_coverage(rows: list[dict], manifest: dict) -> list[str]:
    enabled = {e["code"] for e in manifest["countries"] if e["levels"] == "adm1" and e.get("enabled")}
    seen: dict[str, int] = {}
    problems = []
    for r in rows:
        if r["kind"] in CHECKED_KINDS:
            if r["kind"] in COUNTED_KINDS:
                seen[r["code"]] = seen.get(r["code"], 0) + 1
            if r["code"] not in enabled:
                problems.append(f"{r['code']}: {r['kind']} row for a country that is not an enabled adm1 entry")
        elif r["kind"] != "report":
            problems.append(f"{r['code']} {r['place']}: unknown kind {r['kind']!r}")
    for code in sorted(enabled):
        if seen.get(code, 0) != 1:
            problems.append(f"{code}: {seen.get(code, 0)} adm1/coverage rows, want exactly 1")
    return problems


def _in_ring(x: float, y: float, ring: list) -> bool:
    inside, j = False, len(ring) - 1
    for i in range(len(ring)):
        xi, yi, xj, yj = ring[i][0], ring[i][1], ring[j][0], ring[j][1]
        if (yi > y) != (yj > y) and x < (xj - xi) * (y - yi) / (yj - yi) + xi:
            inside = not inside
        j = i
    return inside


def in_geometry(x: float, y: float, geom: dict) -> bool:
    polys = [geom["coordinates"]] if geom["type"] == "Polygon" else geom["coordinates"]
    return any(_in_ring(x, y, p[0]) and not any(_in_ring(x, y, h) for h in p[1:]) for p in polys)


def units_of(member: bytes, entry: dict) -> list[tuple[str, dict]]:
    fc = json.loads(member)
    out = []
    for f in fc["features"]:
        name = str(f["properties"].get(entry["name_field"], "")).strip()
        out.append((entry.get("name_overrides", {}).get(name, name), f["geometry"]))
    return out


def cached_member(cache_dir: Path, iso3: str, entry: dict) -> bytes:
    """The member from the survey cache (boundary_manifest.Cache naming,
    <iso3>-<hash of the link>.bin), found by the manifest's member_sha256: an
    HDX entry names no fixed link (the loader resolves it at load time), and
    the cache may hold archives of more than one refresh."""
    for f in sorted(cache_dir.glob(f"{iso3.lower()}-*.bin")):
        archive = f.read_bytes()
        if not zipfile.is_zipfile(io.BytesIO(archive)):
            continue
        try:
            member = zipfile.ZipFile(io.BytesIO(archive)).read(entry["member"])
        except KeyError:
            continue
        if hashlib.sha256(member).hexdigest() == entry["member_sha256"]:
            return member
    raise ValueError(f"no cached {iso3.lower()} archive holds {entry['member']} with the manifest's member_sha256")


def check_points(rows: list[dict], manifest: dict, member_for) -> list[str]:
    by_code = {e["code"]: e for e in manifest["countries"]}
    problems = []
    for r in rows:
        if r["kind"] not in CHECKED_KINDS:
            continue
        entry = by_code[r["code"]]
        units = units_of(member_for(entry), entry)
        names = {n for n, _ in units}
        for a in r["aliases"]:
            if a not in names:
                problems.append(f"{r['code']} {r['place']}: alias {a!r} is not a unit of the HDX file")
        x, y = float(r["lon"]), float(r["lat"])
        hits = [n for n, g in units if in_geometry(x, y, g)]
        allowed = set(r["aliases"]) if r["kind"] == "coverage" else {r["expected_name"], *r["aliases"]}
        if not hits:
            problems.append(f"{r['code']} {r['place']}: the point is in no HDX unit")
        elif not set(hits) & allowed:
            problems.append(f"{r['code']} {r['place']}: the point is in {hits}, not in {sorted(allowed)}")
    return problems


def main(argv: list[str] | None = None) -> int:
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("--iso-3166-2", required=True, help=f"iso_3166-2.json from {ISO_FILE_URL}")
    ap.add_argument("--fixture", default=str(DEFAULT_FIXTURE))
    ap.add_argument("--manifest", default=str(DEFAULT_MANIFEST))
    ap.add_argument("--cache-dir", help="boundary_manifest.py survey --cache-dir, for the point checks")
    args = ap.parse_args(argv)

    iso_bytes = Path(args.iso_3166_2).read_bytes()
    rows = read_fixture(Path(args.fixture))
    manifest = json.loads(Path(args.manifest).read_text(encoding="utf-8"))
    problems = check_iso_file(iso_bytes)
    if not problems:
        problems += check_iso_claims(rows, json.loads(iso_bytes))
    problems += check_coverage(rows, manifest)
    checked = [r for r in rows if r["kind"] in CHECKED_KINDS]
    overrides = sum(1 for r in checked if r["kind"] == "override")
    if args.cache_dir:
        iso3 = {}
        survey = REPO_ROOT / "scripts" / "boundaries" / "survey.csv"
        for s in csv.DictReader(survey.open(encoding="utf-8")):
            iso3[s["code"]] = s["iso3"]
        problems += check_points(rows, manifest, lambda e: cached_member(Path(args.cache_dir), iso3[e["code"]], e))
    for p in problems:
        print(f"FAIL  {p}")
    coverage = sorted(r["code"] for r in checked if r["kind"] == "coverage")
    print(f"RESULT: {len(checked)} rows ({len(checked) - len(coverage)} ISO-name rows, {overrides} of them override rows, coverage-only exceptions "
          f"{', '.join(coverage) or 'none'}), points {'checked' if args.cache_dir else 'not checked (no --cache-dir)'}, "
          f"{len(problems)} problem(s)")
    return 1 if problems else 0


if __name__ == "__main__":
    sys.exit(main())
