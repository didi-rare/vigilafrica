#!/usr/bin/env python3
"""
Build and verify entries of the boundary manifest
(api/internal/boundaries/manifest.json, feature-continental-coverage spec §1).

Two subcommands, both stdlib-only (Python 3.9+):

  build   Download one country's HDX COD-AB GeoJSON zip, extract its ADM1
          member (never an `_em` variant), and write that country's manifest
          entry: hdx_dataset and hdx_resource (the dataset name and the
          resource's file name; the loader resolves the download link from
          them at load time, decided 2026-12-10), member, member_sha256,
          vintage (end of the HDX reference period), name_field, pcode_field
          and bbox (the member's extent plus 0.1 degrees, rounded outward to 2
          decimals). An existing entry's `enabled` and `name_overrides` are
          kept, so a refresh is a one-line diff; an override whose key is not a
          unit name of the new member is an error.

              python -I scripts/boundaries/boundary_manifest.py build \\
                  --iso3 NGA --code NG --name Nigeria

  verify  Re-download every entry in the manifest, resolving an HDX entry's
          download link through package_show as the loader does, and check the
          extracted member's SHA-256 against `member_sha256` and every
          `name_overrides` key against the member's unit names. Exits 1 on any
          mismatch, unused override or download failure. Run it on every PR
          that changes the manifest.

              python -I scripts/boundaries/boundary_manifest.py verify

  build-adm0
          Build one country-outline (`adm0`) entry from geoBoundaries gbOpen
          ADM0 at full resolution (never the `_simplified` file), for the
          countries deferred to the shapefile tranche (spec §2, "Deferred
          countries"). archive_url is the content-addressed snapshot URL the
          geoBoundaries API returns; member_sha256 is over that plain file;
          vintage is the year of `boundaryYearRepresented` (YYYY).

              python -I scripts/boundaries/boundary_manifest.py build-adm0 \\
                  --iso3 BWA --code BW --name Botswana

  survey  Task 2.1: for every country in AFRICA (below), ask HDX whether
          COD-AB publishes a GeoJSON zip and record its current download link
          and resource id, ADM1 member, `_em`
          members, reference period, name and P-code fields, feature count,
          sizes, checksum and box; for a country with no GeoJSON, record the
          geoBoundaries ADM0 outline instead. Writes the survey CSV and a
          markdown summary (including TERRITORIES, the African territories with
          no entry). --write-manifest also writes every entry into the
          manifest. --iso-3166-2 (Debian iso-codes' iso_3166-2.json) adds an
          audit of every ADM1 name against ISO 3166-2 subdivision names.

              python -I scripts/boundaries/boundary_manifest.py survey \\
                  --cache-dir <empty dir outside the repo> --write-manifest \\
                  --iso-3166-2 <path>/iso_3166-2.json

  compare Review evidence for a re-pin: the pinned (old) ADM1 member of every
          HDX entry against the current (new) one, from the old manifest and
          survey files (git show <ref>:<path>) and the new survey's download
          cache. Byte size, feature count, names and P-codes added, removed or
          renamed, vertex count and vertices per km of perimeter (a
          simplification indicator), extent and licence; old geometry, where
          it is still available (--old-geometry-dir), for vertex counts on both
          sides. Writes a markdown report and a CSV.

Downloads are untrusted data. They go to a fresh temporary directory (or
--work-dir, which must be empty) and are never written inside the repository.
Run with `python -I` so nothing in the working directory is imported.
"""

from __future__ import annotations

import argparse
import csv
import difflib
import hashlib
import io
import json
import math
import os
import re
import sys
import tempfile
import time
import unicodedata
import urllib.error
import urllib.request
import zipfile
from pathlib import Path

REPO_ROOT = Path(__file__).resolve().parents[2]
DEFAULT_MANIFEST = REPO_ROOT / "api" / "internal" / "boundaries" / "manifest.json"

HDX_PACKAGE_API = "https://data.humdata.org/api/3/action/package_show?id={dataset}"
HDX_DATASET_PAGE = "https://data.humdata.org/dataset/{dataset}"

# Pause between countries in survey and verify, to be polite to HDX: one
# package_show call per dataset per run, and this much time between countries.
DEFAULT_PAUSE_S = 2.0
USER_AGENT = "vigilafrica-boundary-manifest/1.0"

# The loader's defaults: BOUNDARY_MAX_ARCHIVE_BYTES caps the archive, which the
# loader streams to a temporary file on disk (task 4.6, decided 2026-12-10),
# and BOUNDARY_MAX_MEMBER_BYTES the one member it reads into memory. The script
# refuses anything the loader would refuse, so a manifest entry cannot pass
# here and fail there.
MAX_ARCHIVE_BYTES = 512 * 1024 * 1024
MAX_MEMBER_BYTES = 128 * 1024 * 1024

BBOX_PAD_DEG = 0.1

# ADM1 name property, first match wins. The list is the one in
# scripts/generate_boundary_migration.py (ADM1_NAME_CANDIDATES), which produced
# migration 000010; the 2025 HDX release for Nigeria and Ghana uses adm1_name.
ADM1_NAME_CANDIDATES = [
    "adm1_name",
    "ADM1_EN",
    "admin1Name_en",
    "admin1Name",
    "NAME_1",
    "name_en",
    "name",
]

# ADM1 P-code property. generate_boundary_migration.py has no such list; this
# one starts with the 2025 HDX spelling and adds the older COD-AB spellings.
ADM1_PCODE_CANDIDATES = [
    "adm1_pcode",
    "ADM1_PCODE",
    "admin1Pcode",
    "ADM1_PCODE_",
]

ENTRY_KEY_ORDER = [
    "code",
    "name",
    "levels",
    "source",
    "enabled",
    "hdx_dataset",
    "hdx_resource",
    "archive_url",
    "member",
    "member_sha256",
    "vintage",
    "license",
    "attribution",
    "name_field",
    "pcode_field",
    "name_overrides",
    "bbox",
]

GEOBOUNDARIES_API = "https://www.geoboundaries.org/api/current/gbOpen/{iso3}/ADM0/"

DEFAULT_SURVEY_CSV = REPO_ROOT / "scripts" / "boundaries" / "survey.csv"
DEFAULT_SURVEY_MD = REPO_ROOT / "scripts" / "boundaries" / "survey.md"

# The 54 UN member states in Africa (the scoping record's survey set), plus
# Western Sahara, which has its own HDX COD-AB dataset. (ISO 3166-1 alpha-3, alpha-2, the
# English name written to country_name.) Names are the common English short
# names; ISO's inverted forms ("Congo, The Democratic Republic of the") are not
# used because the API returns this name to people.
AFRICA = [
    ("DZA", "DZ", "Algeria"),
    ("AGO", "AO", "Angola"),
    ("BEN", "BJ", "Benin"),
    ("BWA", "BW", "Botswana"),
    ("BFA", "BF", "Burkina Faso"),
    ("BDI", "BI", "Burundi"),
    ("CPV", "CV", "Cabo Verde"),
    ("CMR", "CM", "Cameroon"),
    ("CAF", "CF", "Central African Republic"),
    ("TCD", "TD", "Chad"),
    ("COM", "KM", "Comoros"),
    ("COG", "CG", "Republic of the Congo"),
    ("COD", "CD", "Democratic Republic of the Congo"),
    ("CIV", "CI", "Côte d'Ivoire"),
    ("DJI", "DJ", "Djibouti"),
    ("EGY", "EG", "Egypt"),
    ("GNQ", "GQ", "Equatorial Guinea"),
    ("ERI", "ER", "Eritrea"),
    ("SWZ", "SZ", "Eswatini"),
    ("ETH", "ET", "Ethiopia"),
    ("GAB", "GA", "Gabon"),
    ("GMB", "GM", "Gambia"),
    ("GHA", "GH", "Ghana"),
    ("GIN", "GN", "Guinea"),
    ("GNB", "GW", "Guinea-Bissau"),
    ("KEN", "KE", "Kenya"),
    ("LSO", "LS", "Lesotho"),
    ("LBR", "LR", "Liberia"),
    ("LBY", "LY", "Libya"),
    ("MDG", "MG", "Madagascar"),
    ("MWI", "MW", "Malawi"),
    ("MLI", "ML", "Mali"),
    ("MRT", "MR", "Mauritania"),
    ("MUS", "MU", "Mauritius"),
    ("MAR", "MA", "Morocco"),
    ("MOZ", "MZ", "Mozambique"),
    ("NAM", "NA", "Namibia"),
    ("NER", "NE", "Niger"),
    ("NGA", "NG", "Nigeria"),
    ("RWA", "RW", "Rwanda"),
    ("STP", "ST", "São Tomé and Príncipe"),
    ("SEN", "SN", "Senegal"),
    ("SYC", "SC", "Seychelles"),
    ("SLE", "SL", "Sierra Leone"),
    ("SOM", "SO", "Somalia"),
    ("ZAF", "ZA", "South Africa"),
    ("SSD", "SS", "South Sudan"),
    ("SDN", "SD", "Sudan"),
    ("TZA", "TZ", "Tanzania"),
    ("TGO", "TG", "Togo"),
    ("TUN", "TN", "Tunisia"),
    ("UGA", "UG", "Uganda"),
    ("ZMB", "ZM", "Zambia"),
    ("ZWE", "ZW", "Zimbabwe"),
    ("ESH", "EH", "Western Sahara"),
]

# Entries that are not enabled when first written. Western Sahara: HDX
# publishes its COD-AB (found by the 2026-11-29 survey; the spec had assumed no
# file covers it), so it is loaded to NAME events there instead of dropping
# them under P6; whether it is ingested and offered as a country is a
# maintainer decision, so it starts disabled.
NOT_ENABLED_BY_DEFAULT = {"EH"}

# Countries kept as geoBoundaries ADM0 outlines although HDX publishes their
# GeoJSON. Empty since 2026-12-10: the 7 deferred as shapefile-only in
# 2026-08 (BWA, DJI, LSO, MUS, RWA, SYC, TZA) all publish GeoJSON now and moved
# to named states from HDX, as GAB and MDG did on 2026-11-29. A country with no
# HDX GeoJSON still falls back to an outline.
DEFERRED_ADM0: set[str] = set()

# Licence ids the manifest accepts (the Go validation holds the same list),
# with the short name used in attribution text.
LICENSES = {
    "cc-by-igo": "CC BY-IGO 3.0",
    "cc-by-4.0": "CC BY 4.0",
    "odbl-1.0": "ODbL 1.0",
    "public-domain": "Public domain",
    "cc-by-sa-3.0": "CC BY-SA 3.0",
}

GEOBOUNDARIES_CITATION = ("Runfola, D. et al. (2020). geoBoundaries: A global database of political "
                          "administrative boundaries. PLoS ONE 15(4): e0231866")

# African territories with no manifest entry or outside every file; events
# there match no country and are not stored (P6). HDX COD-AB returns 404 for
# each code marked so (checked 2026-11-29); the Prince Edward Islands and Bir
# Tawil were found by the extents and the spot check's report rows.
TERRITORIES = [
    ("REU", "Réunion (France)", "no HDX COD-AB dataset (404)"),
    ("MYT", "Mayotte (France)", "no HDX COD-AB dataset (404)"),
    ("ATF", "French Southern Territories incl. the Scattered Islands (France)", "no HDX COD-AB dataset (404)"),
    ("SHN", "Saint Helena, Ascension and Tristan da Cunha (UK)", "no HDX COD-AB dataset (404)"),
    ("IOT", "British Indian Ocean Territory (Chagos; claimed by Mauritius)", "no HDX COD-AB dataset (404)"),
    ("ZAF", "Prince Edward Islands (South Africa)", "not in South Africa's COD-AB file (it stops at 34.83°S)"),
    ("—", "Bir Tawil (claimed by neither Egypt nor Sudan)", "in neither country's COD-AB file (spot-check.tsv report row)"),
    ("ESP", "Canary Islands, Ceuta, Melilla and the plazas de soberanía (Spain)", "parts of a European state; not surveyed"),
    ("PRT", "Madeira (Portugal)", "part of a European state; not surveyed"),
]


class ManifestError(Exception):
    """A condition the operator must fix; printed without a traceback."""


# ── Network ────────────────────────────────────────────────────────────────────


class NotFound(ManifestError):
    """HTTP 404: the dataset or file does not exist."""


class TooLarge(ManifestError):
    """The file is larger than the loader would accept."""


# HDX sometimes answers 202 with an empty body while it prepares a dataset
# (seen for TCD and SOM); 429 and 5xx are transient too.
RETRY_STATUSES = {202, 429, 500, 502, 503, 504}


def fetch(url: str, max_bytes: int = MAX_ARCHIVE_BYTES, timeout: int = 300,
          attempts: int = 6, backoff: float = 10.0) -> bytes:
    """GET url, refusing bodies larger than max_bytes. A 202, 429 or 5xx answer,
    an empty body or a dropped connection is retried up to `attempts` times."""
    last = ""
    for attempt in range(1, attempts + 1):
        req = urllib.request.Request(url, headers={"User-Agent": USER_AGENT})
        try:
            with urllib.request.urlopen(req, timeout=timeout) as resp:  # noqa: S310 (https only, checked by caller)
                status = resp.status
                length = resp.headers.get("Content-Length")
                if length is not None and int(length) > max_bytes:
                    raise TooLarge(f"{url}: Content-Length {length} exceeds {max_bytes} bytes")
                body = resp.read(max_bytes + 1)
            if len(body) > max_bytes:
                raise TooLarge(f"{url}: body exceeds {max_bytes} bytes")
            if status == 200 and body:
                return body
            last = f"HTTP {status}, {len(body)} bytes"
        except urllib.error.HTTPError as exc:
            if exc.code == 404:
                raise NotFound(f"{url}: HTTP 404") from None
            if exc.code not in RETRY_STATUSES:
                raise ManifestError(f"{url}: HTTP {exc.code}") from None
            last = f"HTTP {exc.code}"
        except (urllib.error.URLError, TimeoutError, ConnectionError) as exc:
            last = f"{type(exc).__name__}: {exc}"
        if attempt < attempts:
            print(f"  retry {attempt}/{attempts - 1} in {backoff * attempt:.0f}s: {url}: {last}", file=sys.stderr)
            time.sleep(backoff * attempt)
    raise ManifestError(f"{url}: no usable answer after {attempts} attempts (last: {last})")


def hdx_dataset_name(iso3: str) -> str:
    """The HDX COD-AB dataset of a country: cod-ab-<iso3>."""
    return f"cod-ab-{iso3.lower()}"


def hdx_resource_name(iso3: str) -> str:
    """The GeoJSON zip resource of a COD-AB dataset."""
    return f"{iso3.lower()}_admin_boundaries.geojson.zip"


def hdx_package_by_name(dataset: str) -> dict:
    body = fetch(HDX_PACKAGE_API.format(dataset=dataset), max_bytes=16 * 1024 * 1024)
    doc = json.loads(body)
    if not doc.get("success"):
        raise ManifestError(f"HDX package_show for {dataset} did not succeed")
    result = doc["result"]
    if result.get("name") != dataset:
        raise ManifestError(f"HDX package_show for {dataset} answered for {result.get('name')!r}")
    return result


def hdx_package(iso3: str) -> dict:
    return hdx_package_by_name(hdx_dataset_name(iso3))


def geoboundaries_meta(iso3: str) -> dict:
    body = fetch(GEOBOUNDARIES_API.format(iso3=iso3.upper()), max_bytes=1024 * 1024)
    meta = json.loads(body)
    if not isinstance(meta, dict) or meta.get("boundaryType") != "ADM0":
        raise ManifestError(f"geoBoundaries API for {iso3}: unexpected answer")
    return meta


# ── Pure helpers (unit-tested offline in test_boundary_manifest.py) ────────────


def pick_hdx_resource(resources: list[dict], name: str) -> dict:
    """The one resource whose name is exactly `name`, with an https link: the
    rule the loader applies at load time (api/internal/boundaries/resolve.go).
    Returns the resource (id, name, url, last_modified)."""
    matches = [r for r in resources if r.get("name") == name]
    if not matches:
        names = ", ".join(sorted(str(r.get("name")) for r in resources))
        raise ManifestError(f"no resource named {name} (shapefile-only country?); resources: {names}")
    if len(matches) > 1:
        raise ManifestError(f"{len(matches)} resources named {name}")
    url = str(matches[0].get("url", ""))
    if not url.startswith("https://"):
        raise ManifestError(f"resource {name} link is not https: {url}")
    return matches[0]


def pick_geojson_zip(resources: list[dict], iso3: str) -> str:
    """The current download link of the `<iso3>_admin_boundaries.geojson.zip` resource."""
    return str(pick_hdx_resource(resources, hdx_resource_name(iso3))["url"])


def vintage_from_dataset_date(dataset_date: str) -> str:
    """End of HDX's reference period: '[2019-04-17T00:00:00 TO 2025-10-30T23:59:59]' -> '2025-10-30'."""
    m = re.fullmatch(r"\[\s*(\S+)\s+TO\s+(\S+)\s*\]", dataset_date.strip())
    end = m.group(2) if m else dataset_date.strip()
    d = re.match(r"(\d{4}-\d{2}-\d{2})", end)
    if not d:
        raise ManifestError(f"cannot read a date from dataset_date {dataset_date!r}")
    return d.group(1)


def is_em_variant(member: str) -> bool:
    return member.lower().endswith("_em.geojson")


def pick_adm1_member(names: list[str], iso3: str) -> str:
    """The ADM1 GeoJSON member, never an `_em` variant."""
    want = f"{iso3.lower()}_admin1.geojson"
    exact = [n for n in names if n.lower() == want]
    if len(exact) == 1:
        return exact[0]
    candidates = [
        n for n in names
        if re.search(r"admin1\.geojson$|adm1\.geojson$", n.lower()) and not is_em_variant(n)
    ]
    if len(candidates) != 1:
        raise ManifestError(f"expected one ADM1 member like {want}, found {candidates or 'none'} in {names}")
    return candidates[0]


def extract_member(archive: bytes, member: str, max_bytes: int = MAX_MEMBER_BYTES) -> bytes:
    if is_em_variant(member):
        raise ManifestError(f"refusing _em member {member}")
    with zipfile.ZipFile(io.BytesIO(archive)) as zf:
        try:
            info = zf.getinfo(member)
        except KeyError:
            raise ManifestError(f"member {member} not in archive; members: {zf.namelist()}") from None
        if info.file_size > max_bytes:
            raise ManifestError(f"member {member} is {info.file_size} bytes uncompressed, over {max_bytes}")
        with zf.open(info) as fh:
            data = fh.read(max_bytes + 1)
    if len(data) > max_bytes:
        raise ManifestError(f"member {member} exceeds {max_bytes} bytes")
    return data


def _walk_coords(coords, out_x: list, out_y: list) -> None:
    if coords and isinstance(coords[0], (int, float)):
        out_x.append(float(coords[0]))
        out_y.append(float(coords[1]))
        return
    for c in coords:
        _walk_coords(c, out_x, out_y)


def extent(features: list[dict]) -> tuple[float, float, float, float]:
    xs: list[float] = []
    ys: list[float] = []
    for f in features:
        geom = f.get("geometry")
        if not geom:
            raise ManifestError("feature with no geometry")
        _walk_coords(geom["coordinates"], xs, ys)
    if not xs:
        raise ManifestError("no coordinates")
    return min(xs), min(ys), max(xs), max(ys)


def padded_bbox(ext: tuple[float, float, float, float], pad: float = BBOX_PAD_DEG) -> list[float]:
    """Extent plus pad, rounded OUTWARD to 2 decimals so the box never shrinks below the rule."""
    min_x, min_y, max_x, max_y = ext

    def down(v: float) -> float:
        return math.floor(round(v * 100, 6)) / 100

    def up(v: float) -> float:
        return math.ceil(round(v * 100, 6)) / 100

    return [down(min_x - pad), down(min_y - pad), up(max_x + pad), up(max_y + pad)]


def detect_field(features: list[dict], candidates: list[str]) -> str | None:
    """First candidate that is a non-empty string on EVERY feature."""
    for key in candidates:
        if all(isinstance(f.get("properties", {}).get(key), str) and f["properties"][key].strip() for f in features):
            return key
    return None


def check_crs(fc: dict) -> None:
    crs = (fc.get("crs") or {}).get("properties", {}).get("name")
    if crs and not re.search(r"CRS84$|EPSG::?4326$", crs):
        raise ManifestError(f"member CRS is {crs}, not WGS84 lon/lat")


def ordered_entry(entry: dict) -> dict:
    out = {k: entry[k] for k in ENTRY_KEY_ORDER if k in entry}
    out.update({k: v for k, v in entry.items() if k not in out})
    return out


def format_manifest(doc: dict) -> str:
    """One country per line, sorted by code, so a country change is a one-line diff."""
    countries = sorted(doc["countries"], key=lambda e: e["code"])
    lines = [json.dumps(ordered_entry(e), ensure_ascii=False, separators=(", ", ": ")) for e in countries]
    body = ",\n    ".join(lines)
    return (
        "{\n"
        f'  "schema_version": {doc.get("schema_version", 1)},\n'
        '  "countries": [\n'
        f"    {body}\n"
        "  ]\n"
        "}\n"
    )


def unit_names(features: list[dict], name_field: str) -> list[str]:
    """ADM1 unit names as the loader reads them (trimmed), before overrides."""
    return [str((f.get("properties") or {}).get(name_field) or "").strip() for f in features]


def unused_overrides(overrides: dict, names: list[str]) -> list[str]:
    """name_overrides keys that name no unit. The member is pinned by its
    checksum, so such a key is a manifest error; the loader refuses it too
    (ErrUnusedOverride)."""
    have = set(names)
    return sorted(k for k in overrides if k not in have)


def build_entry(*, code: str, name: str, hdx_dataset: str, hdx_resource: str, member: str, member_bytes: bytes,
                vintage: str, existing: dict | None) -> tuple[dict, int]:
    fc = json.loads(member_bytes)
    check_crs(fc)
    features = fc.get("features") or []
    if not features:
        raise ManifestError(f"{member} has no features")
    name_field = detect_field(features, ADM1_NAME_CANDIDATES)
    if name_field is None:
        raise ManifestError(f"no ADM1 name field among {ADM1_NAME_CANDIDATES} is set on every feature")
    pcode_field = detect_field(features, ADM1_PCODE_CANDIDATES)
    entry = {
        "code": code,
        "name": name,
        "levels": "adm1",
        "source": "hdx-cod-ab",
        "enabled": True,
        "hdx_dataset": hdx_dataset,
        "hdx_resource": hdx_resource,
        "member": member,
        "member_sha256": hashlib.sha256(member_bytes).hexdigest(),
        "vintage": vintage,
        "name_field": name_field,
        "name_overrides": {},
        "bbox": padded_bbox(extent(features)),
    }
    if pcode_field:
        entry["pcode_field"] = pcode_field
    # Settings carry over only from an existing adm1 entry: an outline being
    # promoted to named states (GA and MG, 2026-11-29) was disabled because it
    # was an outline, not by a decision about the country.
    if existing and existing.get("levels") == "adm1":
        entry["enabled"] = existing.get("enabled", True)
        entry["name_overrides"] = existing.get("name_overrides", {})
    gone = unused_overrides(entry["name_overrides"], unit_names(features, name_field))
    if gone:
        raise ManifestError(f"{code}: name_overrides keys {gone} name no unit of {member}; "
                            "the source fixed or renamed them: remove or update the override")
    return ordered_entry(entry), len(features)


def hdx_license_id(pkg: dict) -> str:
    lid = str(pkg.get("license_id", "")).strip().lower()
    if lid not in LICENSES:
        raise ManifestError(f"HDX licence {pkg.get('license_id')!r} ({pkg.get('license_title')!r}) is not in {sorted(LICENSES)}")
    return lid


def geoboundaries_license_id(boundary_license: str) -> str:
    t = str(boundary_license).lower()
    if t.strip() == "public domain":
        return "public-domain"
    if "open database license" in t and "1.0" in t:
        return "odbl-1.0"
    if "attribution-sharealike 3.0" in t:
        return "cc-by-sa-3.0"
    if "attribution 4.0" in t:
        return "cc-by-4.0"
    raise ManifestError(f"geoBoundaries licence {boundary_license!r} is not in {sorted(LICENSES)}")


# The OpenStreetMap credit (decided 2026-12-10, P21). It follows the data, not
# the label: an entry gets it when its licence is ODbL or when its stated
# source is OpenStreetMap, whatever licence the publisher put on the file
# (HDX labels Algeria's OSM-derived file CC BY-IGO).
OSM_NOTICE = ("© OpenStreetMap contributors (https://www.openstreetmap.org/copyright), "
              "available under the Open Database License 1.0 (https://opendatacommons.org/licenses/odbl/1-0/).")
OSM_SOURCE_RE = re.compile(r"openstreetmap|\bOSM\b", re.IGNORECASE)


def osm_sourced(source: str) -> bool:
    """Whether a stated source is (or includes) OpenStreetMap."""
    return bool(OSM_SOURCE_RE.search(source or ""))


def needs_osm_notice(license_id: str, source: str) -> bool:
    return license_id == "odbl-1.0" or osm_sourced(source)


def hdx_credit(pkg: dict) -> dict:
    """License id and attribution for an HDX COD-AB entry. HDX publishes no
    notice string, so the attribution names what CC BY-IGO asks to credit: the
    dataset, its source and publisher, the platform and the licence."""
    lid = hdx_license_id(pkg)
    org = (pkg.get("organization") or {}).get("title") or "OCHA"
    source = str(pkg.get("dataset_source") or "").strip()
    text = f"{pkg.get('title', '').strip()}. "
    if source:
        text += f"Source: {source}. "
    text += f"Published by {org} on the Humanitarian Data Exchange (data.humdata.org). Licence: {LICENSES[lid]}."
    if needs_osm_notice(lid, source):
        text += " Contains OpenStreetMap data: " + OSM_NOTICE
    return {"license": lid, "attribution": text}


def geoboundaries_credit(meta: dict) -> dict:
    """License id and attribution for a geoBoundaries outline: the citation
    geoBoundaries asks for, the underlying source and its licence, and for
    ODbL data the OpenStreetMap notice."""
    lid = geoboundaries_license_id(meta.get("boundaryLicense", ""))
    text = (f"geoBoundaries ({GEOBOUNDARIES_CITATION}). Source: {str(meta.get('boundarySource', '')).strip()}. "
            f"Licence: {LICENSES[lid]}.")
    if needs_osm_notice(lid, str(meta.get("boundarySource", ""))):
        text += " © OpenStreetMap contributors (https://www.openstreetmap.org/copyright)."
    return {"license": lid, "attribution": text}


def geoboundaries_vintage(year_represented: str) -> str:
    """The last year in geoBoundaries' boundaryYearRepresented ('2015' or
    '2015 to 2020'), as YYYY: geoBoundaries gives the reference period in
    years only, so no day is invented (the manifest allows YYYY for
    geoboundaries entries only)."""
    years = re.findall(r"\d{4}", str(year_represented))
    if not years:
        raise ManifestError(f"cannot read a year from boundaryYearRepresented {year_represented!r}")
    return max(years)


def pick_geoboundaries_url(meta: dict) -> str:
    """The full-resolution GeoJSON (gjDownloadURL), never the simplified one."""
    url = str(meta.get("gjDownloadURL") or "")
    if not url.startswith("https://"):
        raise ManifestError(f"geoBoundaries gjDownloadURL is not https: {url!r}")
    if "simplified" in url.lower():
        raise ManifestError(f"geoBoundaries gjDownloadURL is a simplified file: {url}")
    return url


def build_adm0_entry(*, code: str, name: str, archive_url: str, file_bytes: bytes, vintage: str,
                     existing: dict | None) -> tuple[dict, int]:
    """An `adm0` (country outline) entry over a plain GeoJSON file. `enabled` is
    false: an outline is loaded to name events, never ingested or offered
    (spec §3 and §4 select enabled `adm1` entries)."""
    fc = json.loads(file_bytes)
    check_crs(fc)
    features = fc.get("features") or []
    if not features:
        raise ManifestError(f"{archive_url} has no features")
    for f in features:
        gtype = (f.get("geometry") or {}).get("type")
        if gtype not in ("Polygon", "MultiPolygon"):
            raise ManifestError(f"{archive_url}: geometry type {gtype!r}, want Polygon or MultiPolygon")
    entry = {
        "code": code,
        "name": name,
        "levels": "adm0",
        "source": "geoboundaries",
        "enabled": False,
        "archive_url": archive_url,
        "member_sha256": hashlib.sha256(file_bytes).hexdigest(),
        "vintage": vintage,
        "bbox": padded_bbox(extent(features)),
    }
    if existing:
        entry["enabled"] = existing.get("enabled", False)
    return ordered_entry(entry), len(features)


# ── ISO 3166-2 names audit (task 4.5) ──────────────────────────────────────────

# Words that name the kind of unit, not the unit; dropped before comparing.
_GENERIC_WORDS = {
    "region", "regions", "province", "provincia", "state", "governorate", "county", "district", "prefecture",
    "municipality", "city", "capital", "territory", "wilaya", "gouvernorat", "muhafazah", "of", "the", "de", "du",
    "des", "la", "le", "les", "d", "l", "et", "and", "al", "el", "ad", "ar", "as", "ash", "an", "at", "az", "ville",
    "regiao", "provincia", "zone", "autonomous", "special", "federal", "administration", "area", "island", "islands",
    "ile", "iles", "ilha", "department", "departement", "division", "commune",
}


def normalise_name(name: str) -> str:
    """Accents, case, punctuation and generic words removed, for comparison only."""
    s = unicodedata.normalize("NFKD", name)
    s = "".join(c for c in s if not unicodedata.combining(c)).lower()
    s = re.sub(r"[^a-z0-9]+", " ", s)
    return " ".join(w for w in s.split() if w not in _GENERIC_WORDS)


def iso_subdivisions(iso_doc: dict, alpha2: str) -> list[dict]:
    return [s for s in iso_doc.get("3166-2", []) if s["code"].split("-")[0] == alpha2]


def audit_names(unit_names: list[str], subdivisions: list[dict]) -> list[dict]:
    """For every unit name with no exact normalised ISO 3166-2 match, the
    closest ISO subdivision and the similarity (difflib ratio, 0..1). A high
    ratio with a different spelling is a typo candidate; a low one is usually a
    different division level or a translation, and is not an error."""
    iso = [(normalise_name(s["name"]), s) for s in subdivisions]
    exact = {n for n, _ in iso}
    out = []
    for name in unit_names:
        n = normalise_name(name)
        if n in exact:
            continue
        best, best_ratio = None, 0.0
        for iso_n, s in iso:
            r = difflib.SequenceMatcher(None, n, iso_n).ratio()
            if r > best_ratio:
                best, best_ratio = s, r
        out.append({
            "unit_name": name,
            "closest_iso_code": best["code"] if best else "",
            "closest_iso_name": best["name"] if best else "",
            "closest_iso_type": best.get("type", "") if best else "",
            "similarity": round(best_ratio, 3),
        })
    return out


# ── Commands ───────────────────────────────────────────────────────────────────


def write_manifest(path: Path, doc: dict) -> None:
    """Replace the manifest atomically: write a sibling temporary file, then
    os.replace, so an interrupted write never leaves a truncated manifest."""
    tmp = path.with_name(path.name + ".tmp")
    tmp.write_text(format_manifest(doc), encoding="utf-8", newline="\n")
    os.replace(tmp, path)


def read_manifest(path: Path) -> dict:
    if not path.exists():
        return {"schema_version": 1, "countries": []}
    return json.loads(path.read_text(encoding="utf-8"))


def work_dir(arg: str | None) -> Path:
    if arg is None:
        return Path(tempfile.mkdtemp(prefix="vigil-boundaries-"))
    p = Path(arg)
    p.mkdir(parents=True, exist_ok=True)
    if any(p.iterdir()):
        raise ManifestError(f"--work-dir {p} must be empty (downloads are untrusted)")
    if REPO_ROOT in p.resolve().parents or p.resolve() == REPO_ROOT:
        raise ManifestError("--work-dir must be outside the repository")
    return p


def cmd_build(args: argparse.Namespace) -> int:
    code = args.code.upper()
    if not re.fullmatch(r"[A-Z]{2}", code):
        raise ManifestError(f"--code must be ISO 3166-1 alpha-2, got {args.code!r}")
    iso3 = args.iso3.lower()
    pkg = hdx_package(iso3)
    resource = pick_hdx_resource(pkg["resources"], hdx_resource_name(iso3))
    url = str(resource["url"])
    vintage = vintage_from_dataset_date(pkg.get("dataset_date", ""))
    archive = fetch(url)
    wd = work_dir(args.work_dir)
    (wd / f"{iso3}.zip").write_bytes(archive)  # kept for inspection; outside the repo
    with zipfile.ZipFile(io.BytesIO(archive)) as zf:
        member = pick_adm1_member(zf.namelist(), iso3)
    data = extract_member(archive, member)

    manifest_path = Path(args.manifest)
    doc = read_manifest(manifest_path)
    existing = next((e for e in doc["countries"] if e["code"] == code), None)
    entry, n = build_entry(code=code, name=args.name, hdx_dataset=hdx_dataset_name(iso3),
                           hdx_resource=hdx_resource_name(iso3), member=member,
                           member_bytes=data, vintage=vintage, existing=existing)
    entry = ordered_entry({**entry, **hdx_credit(pkg)})
    doc["countries"] = [e for e in doc["countries"] if e["code"] != code] + [entry]
    print(json.dumps(entry, ensure_ascii=False))
    print(f"{code}: {n} features, archive {len(archive)} bytes, member {len(data)} bytes, "
          f"dataset_date {pkg.get('dataset_date')}, metadata_modified {pkg.get('metadata_modified')}, "
          f"resource {resource.get('id')} last_modified {resource.get('last_modified')}",
          file=sys.stderr)
    if args.dry_run:
        return 0
    write_manifest(manifest_path, doc)
    print(f"wrote {manifest_path}", file=sys.stderr)
    return 0


def cmd_build_adm0(args: argparse.Namespace) -> int:
    code = args.code.upper()
    if not re.fullmatch(r"[A-Z]{2}", code):
        raise ManifestError(f"--code must be ISO 3166-1 alpha-2, got {args.code!r}")
    meta = geoboundaries_meta(args.iso3)
    url = pick_geoboundaries_url(meta)
    body = fetch(url)
    wd = work_dir(args.work_dir)
    (wd / f"{args.iso3.lower()}-adm0.geojson").write_bytes(body)  # kept for inspection; outside the repo
    manifest_path = Path(args.manifest)
    doc = read_manifest(manifest_path)
    existing = next((e for e in doc["countries"] if e["code"] == code), None)
    entry, n = build_adm0_entry(code=code, name=args.name, archive_url=url, file_bytes=body,
                                vintage=geoboundaries_vintage(meta.get("boundaryYearRepresented", "")),
                                existing=existing)
    entry = ordered_entry({**entry, **geoboundaries_credit(meta)})
    doc["countries"] = [e for e in doc["countries"] if e["code"] != code] + [entry]
    print(json.dumps(entry, ensure_ascii=False))
    print(f"{code}: {n} feature(s), file {len(body)} bytes, license {meta.get('boundaryLicense')!r}, "
          f"source {meta.get('boundarySource')!r}", file=sys.stderr)
    if args.dry_run:
        return 0
    write_manifest(manifest_path, doc)
    print(f"wrote {manifest_path}", file=sys.stderr)
    return 0


# ── Survey (task 2.1) ──────────────────────────────────────────────────────────

# Mirrors AfricaRect in api/internal/boundaries/manifest.go.
AFRICA_RECT = (-26.0, -47.5, 64.0, 38.0)

SURVEY_COLUMNS = [
    "iso3", "code", "name", "planned", "enabled", "hdx_dataset", "hdx_formats", "hdx_geojson",
    "hdx_dataset_date", "vintage", "hdx_metadata_modified", "hdx_license", "geoboundaries_license",
    "geoboundaries_source", "hdx_resource", "hdx_resource_id", "hdx_resource_last_modified",
    "archive_url", "archive_bytes",
    "member", "em_members", "member_bytes", "member_sha256", "features", "name_field", "pcode_field",
    "extent", "bbox", "bbox_in_africa_rect", "license", "attribution", "notes",
]


class Cache:
    """Downloads kept for a re-run, in a directory outside the repository.
    Files are named from the URL's hash; nothing else in the directory is read."""

    def __init__(self, path: Path):
        p = path.resolve()
        if REPO_ROOT in p.parents or p == REPO_ROOT:
            raise ManifestError("--cache-dir must be outside the repository")
        p.mkdir(parents=True, exist_ok=True)
        self.path = p

    def get(self, url: str, label: str) -> tuple[bytes, float]:
        f = self.path / f"{label}-{hashlib.sha256(url.encode()).hexdigest()[:16]}.bin"
        if f.exists():
            return f.read_bytes(), 0.0
        t0 = time.monotonic()
        body = fetch(url)
        dt = time.monotonic() - t0
        f.write_bytes(body)
        return body, dt


def survey_country(iso3: str, code: str, name: str, cache: Cache, existing: dict | None) -> tuple[dict, dict | None, bytes | None]:
    """One survey row, the manifest entry it implies (or None) and the ADM1
    member bytes (for the names audit)."""
    row = {k: "" for k in SURVEY_COLUMNS}
    row.update(iso3=iso3, code=code, name=name)
    notes = []
    try:
        pkg = hdx_package(iso3)
    except NotFound:
        pkg = None
        row["hdx_dataset"] = "no"
    hdx_url = None
    if pkg is not None:
        row["hdx_dataset"] = "yes"
        row["hdx_formats"] = " ".join(sorted({str(r.get("format", "")).upper() for r in pkg.get("resources", [])}))
        row["hdx_dataset_date"] = pkg.get("dataset_date", "")
        row["hdx_metadata_modified"] = str(pkg.get("metadata_modified", ""))[:10]
        row["hdx_license"] = f"{pkg.get('license_title', '')} ({pkg.get('license_id', '')})"
        try:
            # Resolved the way the loader resolves it: the resource of this
            # exact name, its current link (decided 2026-12-10).
            resource = pick_hdx_resource(pkg.get("resources", []), hdx_resource_name(iso3))
            hdx_url = str(resource["url"])
            row["hdx_geojson"] = "yes"
            row.update(hdx_resource=resource.get("name", ""), hdx_resource_id=resource.get("id", ""),
                       hdx_resource_last_modified=resource.get("last_modified", ""))
        except ManifestError:
            row["hdx_geojson"] = "no"
    member_bytes = None
    entry = None

    archive = None
    if hdx_url and iso3 not in DEFERRED_ADM0:
        try:
            archive, _ = cache.get(hdx_url, iso3.lower())
        except TooLarge as exc:
            # The loader refuses an archive over BOUNDARY_MAX_ARCHIVE_BYTES, so
            # an adm1 entry would fail on every run. The country gets an
            # outline instead; raising the cap is a separate decision.
            notes.append(f"HDX GeoJSON zip over the loader's {MAX_ARCHIVE_BYTES}-byte cap ({exc}); "
                         "adm0 outline instead")
    if archive is not None:
        with zipfile.ZipFile(io.BytesIO(archive)) as zf:
            names = zf.namelist()
        member = pick_adm1_member(names, iso3)
        member_bytes = extract_member(archive, member)
        entry, n = build_entry(code=code, name=name, hdx_dataset=hdx_dataset_name(iso3),
                               hdx_resource=hdx_resource_name(iso3), member=member, member_bytes=member_bytes,
                               vintage=vintage_from_dataset_date(pkg.get("dataset_date", "")), existing=existing)
        if existing is None and code in NOT_ENABLED_BY_DEFAULT:
            entry["enabled"] = False
        entry = ordered_entry({**entry, **hdx_credit(pkg)})
        fc = json.loads(member_bytes)
        row.update(planned="adm1", archive_url=hdx_url, archive_bytes=len(archive), member=member,
                   em_members=" ".join(sorted(n_ for n_ in names if is_em_variant(n_))),
                   member_bytes=len(member_bytes), features=n,
                   name_field=entry["name_field"], pcode_field=entry.get("pcode_field", ""),
                   extent=" ".join(f"{v:.4f}" for v in extent(fc["features"])))
        if not entry.get("pcode_field"):
            notes.append("no P-code field found")
    else:
        if iso3 in DEFERRED_ADM0 and hdx_url:
            notes.append("HDX now has GeoJSON; kept as an adm0 outline (deferred by decision)")
        # An outline's HDX dataset licence is recorded above, but the entry's
        # licence is the geoBoundaries file's, which is what is loaded.
        meta = geoboundaries_meta(iso3)
        url = pick_geoboundaries_url(meta)
        body, _ = cache.get(url, iso3.lower() + "-gb-adm0")
        vintage = geoboundaries_vintage(meta.get("boundaryYearRepresented", ""))
        entry, n = build_adm0_entry(code=code, name=name, archive_url=url, file_bytes=body, vintage=vintage,
                                    existing=existing)
        entry = ordered_entry({**entry, **geoboundaries_credit(meta)})
        fc = json.loads(body)
        row.update(planned="adm0", archive_url=url, archive_bytes=len(body), member_bytes=len(body), features=n,
                   hdx_dataset_date=row["hdx_dataset_date"],
                   geoboundaries_license=meta.get("boundaryLicense", ""),
                   geoboundaries_source=meta.get("boundarySource", ""),
                   extent=" ".join(f"{v:.4f}" for v in extent(fc["features"])))
        notes.append(f"geoBoundaries gbOpen ADM0 full resolution, boundaryYearRepresented "
                     f"{meta.get('boundaryYearRepresented')}, buildDate {meta.get('buildDate')}")
    b = entry["bbox"]
    row.update(enabled=str(entry["enabled"]).lower(), vintage=entry["vintage"], member_sha256=entry["member_sha256"],
               license=entry["license"], attribution=entry["attribution"],
               bbox=" ".join(str(v) for v in b),
               bbox_in_africa_rect=str(b[0] >= AFRICA_RECT[0] and b[1] >= AFRICA_RECT[1]
                                       and b[2] <= AFRICA_RECT[2] and b[3] <= AFRICA_RECT[3]).lower())
    row["notes"] = "; ".join(notes)
    return row, entry, member_bytes


def survey_markdown(rows: list[dict], name_rows: list[dict] | None, run_date: str) -> str:
    adm1 = [r for r in rows if r["planned"] == "adm1"]
    adm0 = [r for r in rows if r["planned"] == "adm0"]
    states = [r for r in rows if r["iso3"] != "ESH"]
    with_geojson = [r for r in states if r["hdx_geojson"] == "yes"]
    mb = lambda n: f"{int(n) / 1e6:.1f}" if str(n) else ""  # noqa: E731
    out = [
        "# Boundary survey (feature-continental-coverage task 2.1)",
        "",
        f"Generated by `python -I scripts/boundaries/boundary_manifest.py survey` on {run_date}; the rows are in",
        "`survey.csv` next to this file. Re-run it rather than trusting these figures: HDX refreshes datasets.",
        "",
        f"- African UN member states surveyed: {len(states)}; HDX COD-AB dataset: "
        f"{sum(r['hdx_dataset'] == 'yes' for r in states)}; with a GeoJSON zip: {len(with_geojson)}.",
        f"- Manifest entries: {len(adm1)} `adm1` (HDX COD-AB, of which "
        f"{sum(r['enabled'] == 'true' for r in adm1)} enabled) and {len(adm0)} `adm0` (geoBoundaries outlines).",
        f"- Total download for a first load of every entry: {sum(int(r['archive_bytes']) for r in rows) / 1e6:.0f} MB "
        f"(largest: {max(rows, key=lambda r: int(r['archive_bytes']))['code']}, "
        f"{max(int(r['archive_bytes']) for r in rows) / 1e6:.1f} MB).",
        f"- ADM1 units: {sum(int(r['features']) for r in adm1)}.",
        "",
        "| code | name | level | enabled | units | vintage | archive MB | member MB | name field | P-code field | `_em` members | notes |",
        "|---|---|---|---|---|---|---|---|---|---|---|---|",
    ]
    for r in rows:
        out.append(f"| {r['code']} | {r['name']} | {r['planned']} | {r['enabled']} | {r['features']} | {r['vintage']} | "
                   f"{mb(r['archive_bytes'])} | {mb(r['member_bytes'])} | {r['name_field']} | {r['pcode_field']} | "
                   f"{len(r['em_members'].split()) if r['em_members'] else 0} | {r['notes']} |")
    deferred_now_geojson = [r["iso3"] for r in states if r["iso3"] in DEFERRED_ADM0 and r["hdx_geojson"] == "yes"]
    oversize = [r["iso3"] for r in states if "over the loader's" in r["notes"]]
    out += [
        "",
        "## Against the scoping record's survey (2026-08-02: 45 of 54 with GeoJSON)",
        "",
        f"- With a GeoJSON zip today: {len(with_geojson)} of {len(states)}.",
        f"- Shapefile-only today: {', '.join(r['iso3'] for r in states if r['hdx_geojson'] != 'yes') or 'none'}.",
        f"- Deferred by decision but now publishing GeoJSON (kept as outlines in this release): "
        f"{', '.join(deferred_now_geojson) or 'none'}.",
        "- GAB and MDG, deferred in the scoping record as shapefile-only, now publish GeoJSON and were moved to named "
        "states from HDX COD-AB (decided 2026-11-29).",
        f"- GeoJSON zip larger than the loader's cap ({MAX_ARCHIVE_BYTES} bytes), so an outline instead: "
        f"{', '.join(oversize) or 'none'}.",
        "- Western Sahara has its own COD-AB dataset with GeoJSON (the scoping record and spec assumed no file "
        "covers it); it is a disabled `adm1` entry, so events there are named but it is neither ingested nor offered.",
    ]
    out += [
        "",
        "## Licences",
        "",
        "HDX's dataset licence for every country, and geoBoundaries' `boundaryLicense` for the outlines loaded from",
        "it. The manifest licence is the licence of the file actually loaded; every entry's `attribution` (in",
        "survey.csv and the manifest) is the notice the web app's Data sources section credits. Whether ODbL's",
        "share-alike reaches event names derived from an ODbL outline is open for legal review (not blocking).",
        "",
        "| code | loaded from | manifest licence | HDX dataset licence | geoBoundaries licence | geoBoundaries source |",
        "|---|---|---|---|---|---|",
    ]
    out += [f"| {r['code']} | {'geoBoundaries' if r['planned'] == 'adm0' else 'HDX COD-AB'} | {r['license']} | "
            f"{r['hdx_license']} | {r['geoboundaries_license'] or '-'} | {r['geoboundaries_source'] or '-'} |"
            for r in rows]
    out += [
        "",
        "## African territories with no entry",
        "",
        "Events there match no country and are not stored (decision P6).",
        "",
        "| code | territory | why there is no entry |",
        "|---|---|---|",
    ]
    out += [f"| {c} | {t} | {why} |" for c, t, why in TERRITORIES]
    if name_rows is not None:
        out += [
            "",
            "## ADM1 names against ISO 3166-2",
            "",
            f"{len(name_rows)} ADM1 unit names have no exact match (accents, case, punctuation and generic words such as",
            "\"Region\" ignored) among the country's ISO 3166-2 subdivision names in Debian iso-codes; they are listed",
            "in `survey-names.csv` with the closest ISO name. Most are legitimate (another language, another",
            "transliteration, or ISO lists a different division level); spelling errors in the source become",
            "`name_overrides` (task 4.5).",
        ]
    return "\n".join(out) + "\n"


def cmd_survey(args: argparse.Namespace) -> int:
    cache = Cache(Path(args.cache_dir) if args.cache_dir else Path(tempfile.mkdtemp(prefix="vigil-survey-")))
    print(f"cache: {cache.path}", file=sys.stderr)
    iso_doc = json.loads(Path(args.iso_3166_2).read_text(encoding="utf-8")) if args.iso_3166_2 else None
    only = {c.strip().upper() for c in args.only.split(",")} if args.only else None
    manifest_path = Path(args.manifest)
    doc = read_manifest(manifest_path)
    by_code = {e["code"]: e for e in doc["countries"]}

    rows, name_rows, failures = [], [], []
    for iso3, code, name in AFRICA:
        if only and iso3 not in only:
            continue
        print(f"{iso3} ...", file=sys.stderr)
        try:
            row, entry, member_bytes = survey_country(iso3, code, name, cache, by_code.get(code))
        except Exception as exc:  # report every country, then fail
            failures.append(f"{iso3}: {exc}")
            print(f"FAILED   {iso3}: {exc}", file=sys.stderr)
            continue
        rows.append(row)
        if entry is not None:
            by_code[code] = entry
        if iso_doc is not None and member_bytes is not None:
            fc = json.loads(member_bytes)
            units = []
            for f in fc["features"]:
                n = str(f["properties"].get(row["name_field"], "")).strip()
                units.append((n, str(f["properties"].get(row["pcode_field"], "")) if row["pcode_field"] else ""))
            pcodes = dict(units)
            for a in audit_names([u for u, _ in units], iso_subdivisions(iso_doc, code)):
                name_rows.append({"code": code, "unit_name": a["unit_name"], "pcode": pcodes.get(a["unit_name"], ""),
                                  **{k: v for k, v in a.items() if k != "unit_name"}})
        print(f"  {row['planned']} {row['features']} feature(s), archive {row['archive_bytes']} bytes", file=sys.stderr)
        time.sleep(args.pause)  # one package_show per dataset, spaced out

    if not only:
        out_csv = Path(args.out_csv)
        with out_csv.open("w", encoding="utf-8", newline="") as fh:
            w = csv.DictWriter(fh, fieldnames=SURVEY_COLUMNS, lineterminator="\n")
            w.writeheader()
            w.writerows(rows)
        if iso_doc is not None:
            names_csv = out_csv.with_name(out_csv.stem + "-names.csv")
            cols = ["code", "unit_name", "pcode", "closest_iso_code", "closest_iso_name", "closest_iso_type", "similarity"]
            with names_csv.open("w", encoding="utf-8", newline="") as fh:
                w = csv.DictWriter(fh, fieldnames=cols, lineterminator="\n")
                w.writeheader()
                w.writerows(name_rows)
        Path(args.out_md).write_text(survey_markdown(rows, name_rows if iso_doc is not None else None,
                                                     time.strftime("%Y-%m-%d")), encoding="utf-8", newline="\n")
        print(f"wrote {out_csv} and {args.out_md}", file=sys.stderr)
    if args.write_manifest and failures:
        print(f"NOT writing {manifest_path}: {len(failures)} countr{'y' if len(failures) == 1 else 'ies'} failed; "
              "a partial survey must not drop or keep stale entries", file=sys.stderr)
    elif args.write_manifest:
        doc["countries"] = list(by_code.values())
        write_manifest(manifest_path, doc)
        print(f"wrote {manifest_path}", file=sys.stderr)
    for f in failures:
        print(f"FAILED   {f}")
    return 1 if failures else 0


def resolve_entry_link(entry: dict) -> tuple[str, str]:
    """The link to download an entry from, and a label for the output: for an
    HDX entry the current link of its named resource (package_show, as the
    loader resolves it), for a geoBoundaries outline its fixed archive_url."""
    if entry.get("source") == "hdx-cod-ab":
        pkg = hdx_package_by_name(entry["hdx_dataset"])
        resource = pick_hdx_resource(pkg.get("resources", []), entry["hdx_resource"])
        return str(resource["url"]), f"resource {resource.get('id')} last_modified {resource.get('last_modified')}"
    url = str(entry.get("archive_url", ""))
    if not url.startswith("https://"):
        raise ManifestError("archive_url is not https")
    return url, "fixed link"


def check_entry_member(entry: dict, data: bytes) -> None:
    """member_sha256, and for an adm1 entry every name_overrides key against
    the member's unit names."""
    got = hashlib.sha256(data).hexdigest()
    if got != entry["member_sha256"]:
        raise ManifestError(f"checksum mismatch: manifest {entry['member_sha256']}, downloaded {got}")
    if entry.get("levels") == "adm1" and entry.get("name_overrides"):
        features = json.loads(data).get("features") or []
        gone = unused_overrides(entry["name_overrides"], unit_names(features, entry["name_field"]))
        if gone:
            raise ManifestError(f"name_overrides keys {gone} name no unit of {entry.get('member')}")


def cmd_verify(args: argparse.Namespace) -> int:
    doc = read_manifest(Path(args.manifest))
    failures = 0
    for i, entry in enumerate(doc["countries"]):
        code = entry["code"]
        try:
            link, how = resolve_entry_link(entry)
            body = fetch(link)
            member = entry.get("member")
            data = extract_member(body, member) if member else body
            check_entry_member(entry, data)
            print(f"OK       {code} {member or entry.get('archive_url')} {entry['member_sha256']} ({how})")
        except Exception as exc:  # report every country, then fail
            failures += 1
            print(f"FAILED   {code}: {exc}")
        if i < len(doc["countries"]) - 1:
            time.sleep(args.pause)
    print(f"{len(doc['countries']) - failures}/{len(doc['countries'])} entries verified")
    return 1 if failures else 0


# ── Compare (re-pin review evidence, 2026-12-10) ───────────────────────────────

EARTH_RADIUS_KM = 6371.0088


def _rings(geom: dict) -> list[list]:
    t, c = geom.get("type"), geom.get("coordinates") or []
    if t == "Polygon":
        return list(c)
    if t == "MultiPolygon":
        return [ring for poly in c for ring in poly]
    raise ManifestError(f"geometry type {t!r}, want Polygon or MultiPolygon")


def _haversine_km(a: list, b: list) -> float:
    lon1, lat1, lon2, lat2 = map(math.radians, (a[0], a[1], b[0], b[1]))
    h = math.sin((lat2 - lat1) / 2) ** 2 + math.cos(lat1) * math.cos(lat2) * math.sin((lon2 - lon1) / 2) ** 2
    return 2 * EARTH_RADIUS_KM * math.asin(min(1.0, math.sqrt(h)))


def geometry_stats(features: list[dict]) -> dict:
    """Vertex count (every ring position, closing ones included), total ring
    length in km (haversine) and vertices per km: a full-resolution boundary
    keeps its density when re-published, a simplified one loses most of it."""
    vertices, km = 0, 0.0
    for f in features:
        for ring in _rings(f.get("geometry") or {}):
            vertices += len(ring)
            km += sum(_haversine_km(ring[i], ring[i + 1]) for i in range(len(ring) - 1))
    return {"vertices": vertices, "perimeter_km": round(km, 1),
            "vertices_per_km": round(vertices / km, 3) if km else 0.0}


def _vertex_set(features: list[dict], places: int = 7) -> set:
    return {(round(p[0], places), round(p[1], places))
            for f in features for ring in _rings(f.get("geometry") or {}) for p in ring}


def _nearest_m(points: list, index: dict, cell: float) -> list[float]:
    """Distance in metres (equirectangular, fine at these scales) from each
    point to the nearest point of index (a grid of cell degrees), searching
    rings of cells outward until one is found and one more ring is checked."""
    out = []
    for x, y in points:
        cx, cy = int(math.floor(x / cell)), int(math.floor(y / cell))
        best, r, found_at = None, 0, None
        while True:
            for i in range(cx - r, cx + r + 1):
                for j in range(cy - r, cy + r + 1):
                    if max(abs(i - cx), abs(j - cy)) != r:
                        continue
                    for qx, qy in index.get((i, j), ()):
                        dx = (qx - x) * math.cos(math.radians((qy + y) / 2)) * 111320.0
                        dy = (qy - y) * 110540.0
                        d = math.hypot(dx, dy)
                        if best is None or d < best:
                            best = d
            if best is not None and found_at is None:
                found_at = r
            if found_at is not None and r >= found_at + 1:
                break
            r += 1
            if r > 400:  # 400 cells; nothing that far is a boundary of the same country
                break
        out.append(best if best is not None else float("inf"))
    return out


def vertex_displacement(old: list[dict], new: list[dict], cell: float = 0.02) -> dict:
    """Vertex-to-vertex distances between two versions of a file: for each
    side, the distance from each of its vertices to the nearest vertex of the
    other (an upper bound on the distance to the other's outline), as p50, p95
    and max (the directed vertex Hausdorff distance), and the share of new
    vertices that are exactly old ones. A simplification keeps a subset of the
    old vertices: nearly every new vertex is an old one and the old-to-new
    distances grow."""
    def index_of(vs):
        idx: dict = {}
        for x, y in vs:
            idx.setdefault((int(math.floor(x / cell)), int(math.floor(y / cell))), []).append((x, y))
        return idx

    ov, nv = _vertex_set(old), _vertex_set(new)

    def summary(ds):
        ds = sorted(ds)
        if not ds:
            return {"p50_m": 0, "p95_m": 0, "max_m": 0}
        return {"p50_m": round(ds[len(ds) // 2]), "p95_m": round(ds[int(len(ds) * 0.95) - 1 if len(ds) > 1 else 0]),
                "max_m": round(ds[-1])}

    return {"old_vertices_distinct": len(ov), "new_vertices_distinct": len(nv),
            "new_in_old_share": round(len(nv & ov) / len(nv), 3) if nv else 0.0,
            "new_to_old": summary(_nearest_m(sorted(nv), index_of(ov), cell)),
            "old_to_new": summary(_nearest_m(sorted(ov), index_of(nv), cell))}


def cached_member(cache_dir: Path, iso3: str, member: str, sha: str) -> tuple[bytes, int] | None:
    """The member whose SHA-256 is sha, from the survey cache's archives for
    iso3, and its archive's size. Archives are found by checksum, not by link,
    because an HDX link changes with every refresh."""
    for f in sorted(cache_dir.glob(f"{iso3.lower()}-*.bin")):
        body = f.read_bytes()
        if not zipfile.is_zipfile(io.BytesIO(body)):
            continue
        try:
            data = extract_member(body, member)
        except ManifestError:
            continue
        if hashlib.sha256(data).hexdigest() == sha:
            return data, len(body)
    return None


COMPARE_COLUMNS = [
    "code", "iso3", "old_member_sha256", "new_member_sha256", "content_changed",
    "old_archive_bytes", "new_archive_bytes", "old_member_bytes", "new_member_bytes", "member_bytes_ratio",
    "old_features", "new_features", "old_vintage", "new_vintage", "old_name_field", "new_name_field",
    "old_pcode_field", "new_pcode_field", "old_pcode_example", "new_pcode_example",
    "names_compared", "names_added", "names_removed", "pcodes_added", "pcodes_removed",
    "old_non_iso_names_gone", "new_non_iso_names",
    "old_vertices", "new_vertices", "vertex_ratio", "old_vertices_per_km", "new_vertices_per_km",
    "new_perimeter_km", "new_bytes_per_vertex", "est_old_vertices", "est_vertex_ratio", "simplification_signal",
    "new_in_old_share", "old_to_new_p95_m", "old_to_new_max_m", "new_to_old_p95_m",
    "new_to_old_max_m", "old_extent", "new_extent", "extent_max_shift_deg", "old_bbox", "new_bbox",
    "old_license", "new_license", "attribution_changed", "overrides", "overrides_unused", "notes",
]


def _read_csv(path: Path | None) -> list[dict]:
    if path is None or not path.exists():
        return []
    with path.open(encoding="utf-8", newline="") as fh:
        return list(csv.DictReader(fh))


def compare_country(code: str, iso3: str, old: dict | None, new: dict, old_row: dict, new_row: dict,
                    old_names_rows: list[dict], new_names_rows: list[dict], new_member: bytes | None,
                    new_archive_bytes: int | None, old_geometry: list[dict] | None) -> dict:
    r = {k: "" for k in COMPARE_COLUMNS}
    notes = []
    r.update(code=code, iso3=iso3, new_member_sha256=new["member_sha256"], new_vintage=new.get("vintage", ""),
             new_name_field=new.get("name_field", ""), new_pcode_field=new.get("pcode_field", ""),
             new_license=new.get("license", ""), new_bbox=" ".join(str(v) for v in new.get("bbox", [])),
             overrides="; ".join(f"{k} -> {v}" for k, v in sorted((new.get("name_overrides") or {}).items())))
    if old is not None:
        r.update(old_member_sha256=old["member_sha256"], old_vintage=old.get("vintage", ""),
                 old_name_field=old.get("name_field", ""), old_pcode_field=old.get("pcode_field", ""),
                 old_license=old.get("license", ""), old_bbox=" ".join(str(v) for v in old.get("bbox", [])),
                 attribution_changed=str(old.get("attribution") != new.get("attribution")).lower())
        if old.get("levels") != new.get("levels") or old.get("source") != new.get("source"):
            notes.append(f"was {old.get('levels')} from {old.get('source')}, now {new.get('levels')} from {new.get('source')}")
    r["content_changed"] = str(old is None or old["member_sha256"] != new["member_sha256"]).lower()
    r.update(old_archive_bytes=old_row.get("archive_bytes", ""), old_member_bytes=old_row.get("member_bytes", ""),
             old_features=old_row.get("features", ""), old_extent=old_row.get("extent", ""),
             new_archive_bytes=new_archive_bytes if new_archive_bytes is not None else new_row.get("archive_bytes", ""),
             new_extent=new_row.get("extent", ""))
    if new_member is None:
        notes.append("new member not in the cache: run survey with this --cache-dir first")
        r["notes"] = "; ".join(notes)
        return r
    fc = json.loads(new_member)
    feats = fc.get("features") or []
    nf, pf = new.get("name_field", ""), new.get("pcode_field", "")
    new_names = unit_names(feats, nf)
    new_pcodes = [str((f.get("properties") or {}).get(pf) or "").strip() for f in feats] if pf else []
    st = geometry_stats(feats)
    r["new_bytes_per_vertex"] = round(len(new_member) / st["vertices"], 1) if st["vertices"] else ""
    r.update(new_member_bytes=len(new_member), new_features=len(feats), new_vertices=st["vertices"],
             new_vertices_per_km=st["vertices_per_km"], new_perimeter_km=st["perimeter_km"],
             new_pcode_example=new_pcodes[0] if new_pcodes else "",
             new_extent=" ".join(f"{v:.4f}" for v in extent(feats)))
    r["overrides_unused"] = " | ".join(unused_overrides(new.get("name_overrides") or {}, new_names))
    if r["old_member_bytes"]:
        r["member_bytes_ratio"] = round(len(new_member) / int(r["old_member_bytes"]), 3)
    if r["old_extent"]:
        o = [float(v) for v in r["old_extent"].split()]
        n = [float(v) for v in r["new_extent"].split()]
        r["extent_max_shift_deg"] = round(max(abs(a - b) for a, b in zip(o, n)), 4)
    old_pcodes_seen = [x["pcode"] for x in old_names_rows if x.get("pcode")]
    r["old_pcode_example"] = old_pcodes_seen[0] if old_pcodes_seen else ""
    old_non_iso = {x["unit_name"] for x in old_names_rows}
    new_non_iso = {x["unit_name"] for x in new_names_rows}
    r["old_non_iso_names_gone"] = " | ".join(sorted(old_non_iso - set(new_names)))
    r["new_non_iso_names"] = " | ".join(sorted(new_non_iso - old_non_iso))
    if old_geometry is not None:
        old_names = [str((f.get("properties") or {}).get("name") or "").strip() for f in old_geometry]
        old_pc = [str((f.get("properties") or {}).get("pcode") or "").strip() for f in old_geometry]
        renamed = dict(new.get("name_overrides") or {})
        new_as_loaded = [renamed.get(n, n) for n in new_names]
        ost = geometry_stats(old_geometry)
        disp = vertex_displacement(old_geometry, feats)
        r.update(names_compared="all (old geometry)",
                 names_added=" | ".join(sorted(set(new_as_loaded) - set(old_names))),
                 names_removed=" | ".join(sorted(set(old_names) - set(new_as_loaded))),
                 pcodes_added=" | ".join(sorted(set(new_pcodes) - set(old_pc))[:8]) + (" ..." if len(set(new_pcodes) - set(old_pc)) > 8 else ""),
                 pcodes_removed=" | ".join(sorted(set(old_pc) - set(new_pcodes))[:8]) + (" ..." if len(set(old_pc) - set(new_pcodes)) > 8 else ""),
                 old_vertices=ost["vertices"], old_vertices_per_km=ost["vertices_per_km"],
                 vertex_ratio=round(st["vertices"] / ost["vertices"], 3) if ost["vertices"] else "",
                 new_in_old_share=disp["new_in_old_share"],
                 old_to_new_p95_m=disp["old_to_new"]["p95_m"], old_to_new_max_m=disp["old_to_new"]["max_m"],
                 new_to_old_p95_m=disp["new_to_old"]["p95_m"], new_to_old_max_m=disp["new_to_old"]["max_m"],
                 old_pcode_example=old_pc[0] if old_pc else r["old_pcode_example"])
    else:
        r["names_compared"] = "names with no ISO 3166-2 match only (old geometry unavailable)"
    r["notes"] = "; ".join(notes)
    return r


def estimate_old_vertices(rows: list[dict]) -> float | None:
    """Where the old geometry is gone, estimate its vertex count from its
    bytes: old member bytes / the old bytes per vertex measured on the
    countries whose old geometry is available. An estimate, labelled as one:
    it assumes the old files were written alike (the new ones are, at about
    35 bytes per vertex with 15 decimals)."""
    measured = [int(r["old_member_bytes"]) / int(r["old_vertices"]) for r in rows if r["old_vertices"] and r["old_member_bytes"]]
    if not measured:
        return None
    bpv = sum(measured) / len(measured)
    for r in rows:
        if not r["old_member_bytes"] or not r["new_vertices"]:
            continue
        if r["old_vertices"]:
            ratio = float(r["vertex_ratio"])
        else:
            r["est_old_vertices"] = round(int(r["old_member_bytes"]) / bpv)
            ratio = round(int(r["new_vertices"]) / r["est_old_vertices"], 3)
            r["est_vertex_ratio"] = ratio
        r["simplification_signal"] = ("strong" if ratio < 0.5 else "some" if ratio < 0.9 else "none")
    return bpv


def compare_markdown(rows: list[dict], run_date: str, args: argparse.Namespace, old_bpv: float | None = None) -> str:
    changed = [r for r in rows if r["content_changed"] == "true"]
    with_old_geom = [r for r in rows if r["old_vertices"]]
    out = [
        "# HDX COD-AB re-pin: pinned (old) ADM1 members against current (new) ones",
        "",
        f"Generated by `python -I scripts/boundaries/boundary_manifest.py compare` on {run_date}; the rows are in",
        f"`{Path(args.out_csv).name}` next to this file. Old: the manifest and survey files at the pinned commit",
        f"({args.old_label}); new: this manifest and the survey's download cache.",
        "",
        f"- HDX entries compared: {len(rows)}; ADM1 content changed (member checksum): {len(changed)}; licence "
        f"changed: {sum(1 for r in rows if r['old_license'] not in ('', r['new_license']))}; simplification signal "
        f"strong: {', '.join(r['code'] for r in rows if r['simplification_signal'] == 'strong') or 'none'}; some: "
        f"{', '.join(r['code'] for r in rows if r['simplification_signal'] == 'some') or 'none'}.",
        f"- Old geometry available for vertex counts on both sides: {', '.join(r['code'] for r in with_old_geom) or 'none'}.",
        "  For every other country the old file can no longer be downloaded (HDX removed the old resources),",
        "  so its old side is what the 2026-11-29 survey recorded: bytes, features, extent, checksum, fields,",
        "  and the names that had no ISO 3166-2 match.",
        "- Simplification indicator: vertices per km of ring length (haversine) on the new file; where the old",
        "  geometry exists, the vertex ratio, the share of new vertices that are exactly old ones (a",
        "  Douglas-Peucker-style simplification keeps a subset, so this share is near 1 while the count drops) and",
        "  vertex-to-vertex distances in both directions.",
        f"- **Estimated** old vertices (`est. old`), where the old geometry is gone: old member bytes / "
        f"{old_bpv:.1f} bytes per vertex, the mean measured on the old files that remain. Not a measurement:"
        if old_bpv else "- No old geometry, so no vertex estimate.",
        "  it assumes the old files were written alike. Signal: `strong` when the new file has under half the",
        "  (estimated) old vertices, `some` under 90%, `none` otherwise. A drop can also be a different, coarser",
        "  source rather than a simplification of the same lines; only the old file could tell them apart.",
        "",
        "| code | member MB old -> new | features | vertices old -> new | ratio | signal | v/km new | extent shift deg | non-ISO names gone / new | P-code old -> new | vintage | overrides unused |",
        "|---|---|---|---|---|---|---|---|---|---|---|---|",
    ]
    mb = lambda n: f"{int(n) / 1e6:.2f}" if str(n) else "?"  # noqa: E731
    for r in rows:
        feats = r["new_features"] if r["old_features"] == str(r["new_features"]) else f"{r['old_features'] or '?'} -> {r['new_features']}"
        if r["old_vertices"]:
            verts, ratio = f"{r['old_vertices']} -> {r['new_vertices']}", r["vertex_ratio"]
        elif r["est_old_vertices"]:
            verts, ratio = f"est. {r['est_old_vertices']} -> {r['new_vertices']}", f"est. {r['est_vertex_ratio']}"
        else:
            verts, ratio = f"? -> {r['new_vertices']}", "?"
        pce = f"{r['old_pcode_example'] or '?'} -> {r['new_pcode_example']}"
        names = f"{r['old_non_iso_names_gone'] or '-'} / {r['new_non_iso_names'] or '-'}".replace(" | ", ", ")
        vint = r["new_vintage"] if r["old_vintage"] == r["new_vintage"] else f"{r['old_vintage']} -> {r['new_vintage']}"
        if r["old_license"] not in ("", r["new_license"]):
            vint += f"; licence {r['old_license']} -> {r['new_license']}"
        out.append(f"| {r['code']} | {mb(r['old_member_bytes'])} -> {mb(r['new_member_bytes'])} | {feats} | {verts} | {ratio} | "
                   f"{r['simplification_signal'] or '?'} | {r['new_vertices_per_km']} | {r['extent_max_shift_deg']} | {names} | "
                   f"{pce} | {vint} | {r['overrides_unused'] or '-'} |")
    for r in with_old_geom:
        out += [
            "",
            f"## {r['code']}: old geometry against new",
            "",
            f"- Vertices {r['old_vertices']} -> {r['new_vertices']} (ratio {r['vertex_ratio']}); vertices per km "
            f"{r['old_vertices_per_km']} -> {r['new_vertices_per_km']}.",
            f"- Share of new vertices that are exactly old vertices: {r['new_in_old_share']}.",
            f"- Old vertex to nearest new vertex: p95 {r['old_to_new_p95_m']} m, max {r['old_to_new_max_m']} m; "
            f"new to old: p95 {r['new_to_old_p95_m']} m, max {r['new_to_old_max_m']} m.",
            f"- Names added: {r['names_added'] or 'none'}; removed: {r['names_removed'] or 'none'}.",
            f"- P-codes added: {r['pcodes_added'] or 'none'}; removed: {r['pcodes_removed'] or 'none'}.",
        ]
    notes = [r for r in rows if r["notes"]]
    if notes:
        out += ["", "## Notes", ""] + [f"- {r['code']}: {r['notes']}" for r in notes]
    return "\n".join(out) + "\n"


def cmd_compare(args: argparse.Namespace) -> int:
    old_doc = json.loads(Path(args.old_manifest).read_text(encoding="utf-8"))
    new_doc = read_manifest(Path(args.manifest))
    old_by = {e["code"]: e for e in old_doc["countries"]}
    old_rows = {r["code"]: r for r in _read_csv(Path(args.old_survey))}
    new_rows = {r["code"]: r for r in _read_csv(Path(args.new_survey))}
    old_names = _read_csv(Path(args.old_names)) if args.old_names else []
    new_names = _read_csv(Path(args.new_names)) if args.new_names else []
    iso3_of = {c: i for i, c, _ in AFRICA}
    cache = Path(args.cache_dir)
    geom_dir = Path(args.old_geometry_dir) if args.old_geometry_dir else None
    rows = []
    for e in sorted(new_doc["countries"], key=lambda x: x["code"]):
        if e.get("source") != "hdx-cod-ab":
            continue
        code, iso3 = e["code"], iso3_of[e["code"]]
        found = cached_member(cache, iso3, e["member"], e["member_sha256"])
        og = None
        if geom_dir is not None and (geom_dir / f"{code}.geojson").exists():
            og = json.loads((geom_dir / f"{code}.geojson").read_text(encoding="utf-8")).get("features")
        rows.append(compare_country(
            code, iso3, old_by.get(code), e, old_rows.get(code, {}), new_rows.get(code, {}),
            [x for x in old_names if x["code"] == code], [x for x in new_names if x["code"] == code],
            found[0] if found else None, found[1] if found else None, og))
        print(f"{code}: compared", file=sys.stderr)
    old_bpv = estimate_old_vertices(rows)
    with Path(args.out_csv).open("w", encoding="utf-8", newline="") as fh:
        w = csv.DictWriter(fh, fieldnames=COMPARE_COLUMNS, lineterminator="\n")
        w.writeheader()
        w.writerows(rows)
    Path(args.out_md).write_text(compare_markdown(rows, time.strftime("%Y-%m-%d"), args, old_bpv), encoding="utf-8", newline="\n")
    print(f"wrote {args.out_csv} and {args.out_md}", file=sys.stderr)
    missing = [r["code"] for r in rows if "not in the cache" in r["notes"]]
    return 1 if missing else 0


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("--manifest", default=str(DEFAULT_MANIFEST), help="manifest path (default: %(default)s)")
    sub = parser.add_subparsers(dest="command", required=True)

    b = sub.add_parser("build", help="build or refresh one country's entry")
    b.add_argument("--iso3", required=True, help="HDX country code, e.g. NGA (dataset cod-ab-nga)")
    b.add_argument("--code", required=True, help="ISO 3166-1 alpha-2 code, e.g. NG")
    b.add_argument("--name", required=True, help="canonical English name, e.g. Nigeria")
    b.add_argument("--work-dir", help="empty directory outside the repo for the download (default: a fresh temp dir)")
    b.add_argument("--dry-run", action="store_true", help="print the entry without writing the manifest")
    b.set_defaults(func=cmd_build)

    a = sub.add_parser("build-adm0", help="build or refresh one geoBoundaries ADM0 outline entry")
    a.add_argument("--iso3", required=True, help="ISO 3166-1 alpha-3 code, e.g. BWA")
    a.add_argument("--code", required=True, help="ISO 3166-1 alpha-2 code, e.g. BW")
    a.add_argument("--name", required=True, help="canonical English name, e.g. Botswana")
    a.add_argument("--work-dir", help="empty directory outside the repo for the download (default: a fresh temp dir)")
    a.add_argument("--dry-run", action="store_true", help="print the entry without writing the manifest")
    a.set_defaults(func=cmd_build_adm0)

    s = sub.add_parser("survey", help="survey every African country (task 2.1)")
    s.add_argument("--cache-dir", help="directory outside the repo where downloads are kept for a re-run "
                                       "(default: a fresh temp dir)")
    s.add_argument("--out-csv", default=str(DEFAULT_SURVEY_CSV), help="survey CSV (default: %(default)s)")
    s.add_argument("--out-md", default=str(DEFAULT_SURVEY_MD), help="markdown summary (default: %(default)s)")
    s.add_argument("--iso-3166-2", help="Debian iso-codes iso_3166-2.json, for the ADM1 names audit")
    s.add_argument("--only", help="comma-separated ISO3 codes; writes no survey files (manifest only)")
    s.add_argument("--write-manifest", action="store_true", help="write every surveyed entry into the manifest")
    s.add_argument("--pause", type=float, default=DEFAULT_PAUSE_S, help="seconds between countries (default %(default)s)")
    s.set_defaults(func=cmd_survey)

    v = sub.add_parser("verify", help="re-download every entry and check member_sha256 and name_overrides")
    v.add_argument("--pause", type=float, default=DEFAULT_PAUSE_S, help="seconds between countries (default %(default)s)")
    v.set_defaults(func=cmd_verify)

    c = sub.add_parser("compare", help="old pinned ADM1 members against the current ones (re-pin evidence)")
    c.add_argument("--old-manifest", required=True, help="the pinned manifest (git show <ref>:api/internal/boundaries/manifest.json)")
    c.add_argument("--old-survey", required=True, help="the pinned survey.csv (git show <ref>:scripts/boundaries/survey.csv)")
    c.add_argument("--old-names", help="the pinned survey-names.csv")
    c.add_argument("--old-label", default="the pinned commit", help="how the report names the old side")
    c.add_argument("--old-geometry-dir", help="directory of <CODE>.geojson old ADM1 geometries (name, pcode), where available")
    c.add_argument("--new-survey", default=str(DEFAULT_SURVEY_CSV), help="the new survey.csv (default: %(default)s)")
    c.add_argument("--new-names", default=str(DEFAULT_SURVEY_CSV.with_name("survey-names.csv")),
                   help="the new survey-names.csv (default: %(default)s)")
    c.add_argument("--cache-dir", required=True, help="the new survey's --cache-dir")
    c.add_argument("--out-csv", default=str(REPO_ROOT / "scripts" / "boundaries" / "repin-compare.csv"))
    c.add_argument("--out-md", default=str(REPO_ROOT / "scripts" / "boundaries" / "repin-compare.md"))
    c.set_defaults(func=cmd_compare)

    args = parser.parse_args(argv)
    try:
        return args.func(args)
    except ManifestError as exc:
        print(f"error: {exc}", file=sys.stderr)
        return 2


if __name__ == "__main__":
    sys.exit(main())
