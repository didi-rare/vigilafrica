#!/usr/bin/env python3
"""Summarise a boundary-load bench run (scripts/bench-boundary-load/run.sh).

    python -I scripts/bench-boundary-load/report.py OUT_DIR

Reads OUT_DIR/load/api.log (the API's JSON log), OUT_DIR/load/mem.txt (memory
samples), OUT_DIR/second/api.log, equivalence.txt and spot-check.txt, and
writes OUT_DIR/per-country.csv and OUT_DIR/summary.md. Stdlib only.

Per country, from the loader's "boundary load committed" line: units, archive
and member bytes, tx_ms (the load transaction: swap, ADM0 union,
re-enrichment, provenance) and duration_ms (download + extract + parse +
transaction). The country's window is [commit time - duration_ms, commit
time]; its peak memory is the largest VmRSS sampled in that window (samples
every 0.25 s, placed to about 1 s; see run.sh). The run's peak is VmHWM, the
kernel's high-water mark for the process's resident set.

Exits 1 when the API was OOM-killed in a phase, its memory evidence is missing
or unreadable (runs from f032e8c on record it; older runs are labelled), a
country failed to load, the
load never completed, or the second start did anything but skip (a load, a
failure, a deferral).
"""

from __future__ import annotations

import csv
import json
import re
import statistics
import sys
from datetime import datetime
from pathlib import Path

LEASE_TTL_S = 300
TX_CRITERION_S = 150  # spec §2: under half the lease TTL


def parse_time(s: str) -> float:
    # Go's RFC 3339 with nanoseconds; Python takes microseconds.
    m = re.match(r"(.*T\d\d:\d\d:\d\d)(\.\d+)?(Z|[+-]\d\d:\d\d)$", s)
    if not m:
        raise ValueError(s)
    frac = (m.group(2) or ".0")[:7]
    tz = "+00:00" if m.group(3) == "Z" else m.group(3)
    return datetime.fromisoformat(m.group(1) + frac + tz).timestamp()


def read_log(path: Path) -> list[dict]:
    out = []
    if not path.exists():
        return out
    for line in path.read_text(encoding="utf-8", errors="replace").splitlines():
        line = line.strip()
        if not line.startswith("{"):
            continue
        try:
            rec = json.loads(line)
        except json.JSONDecodeError:
            continue
        if "time" in rec:
            rec["_t"] = parse_time(rec["time"])
        out.append(rec)
    return out


def read_samples(path: Path) -> tuple[list[tuple[float, int]], int]:
    """[(time, rss_kb)], max VmHWM kB."""
    raw = []
    if path.exists():
        for line in path.read_text(encoding="utf-8").splitlines():
            parts = line.split()
            if len(parts) != 4 or not all(parts):
                continue
            try:
                raw.append((int(parts[0]), float(parts[1]), int(parts[2]), int(parts[3])))
            except ValueError:
                continue
    if not raw:
        return [], 0
    offset = statistics.median(e - u for e, u, _, _ in raw) + 0.5
    return [(u + offset, rss) for _, u, rss, _ in raw], max(h for _, _, _, h in raw)


def read_disk(path: Path) -> list[int] | None:
    """BOUNDARY_TMP_DIR sizes (kB) from disk.txt, or None when the run did not
    record them (it predates task 4.6's harness)."""
    if not path.exists():
        return None
    sizes = []
    for line in path.read_text(encoding="utf-8").splitlines():
        parts = line.split()
        if len(parts) == 3 and parts[2].isdigit():
            sizes.append(int(parts[2]))
    return sizes


def read_kv(path: Path) -> dict[str, str]:
    """`key value` lines (cgroup.txt) or `key=value` pairs (container-state.txt)."""
    out: dict[str, str] = {}
    if path.exists():
        for line in path.read_text(encoding="utf-8", errors="replace").splitlines():
            for part in (line.split() if "=" in line else [line]):
                k, sep, v = part.partition("=") if "=" in part else part.partition(" ")
                if sep:
                    out[k.strip()] = v.strip()
    return out


def docker_bytes(size: str) -> int | None:
    """docker run --memory syntax (1g, 512m, 1073741824) in bytes."""
    s = size.strip().lower()
    mult = {"b": 1, "k": 1024, "m": 1024 ** 2, "g": 1024 ** 3}.get(s[-1:], 0)
    digits = s[:-1] if mult else s
    if not digits.isdigit():
        return None
    return int(digits) * (mult or 1)


def requested_memory(out: Path) -> str | None:
    """API_MEMORY as versions.txt records it ('1g', 'none'), or None when the
    run predates the memory-limit harness (f032e8c) and recorded no state."""
    v = read_kv(out / "versions.txt")
    return v.get("api_memory")


def phase_memory(out: Path, phase: str, requested: str | None) -> tuple[str, bool, list[str]]:
    """A line on the phase's memory limit and OOM state, whether the API was
    OOM-killed, and what is missing. Fail-closed: when the harness recorded
    the state (requested is not None), a missing or unreadable OOM flag,
    oom_kill count or cgroup peak is a problem, never "not OOM-killed"; with a
    limit requested, memory.max must equal it."""
    if requested is None:
        return f"{phase}: not recorded (this run predates the memory-limit harness)", False, []
    cg = read_kv(out / phase / "cgroup.txt")
    st = read_kv(out / phase / "container-state.txt")
    missing = []
    oom_flag = st.get("oom_killed")
    if oom_flag not in ("true", "false"):
        missing.append(f"{phase}: container-state.txt has no readable OOMKilled flag")
    oom_kill = cg.get("memory.events.oom_kill", "")
    if not oom_kill.isdigit():
        missing.append(f"{phase}: cgroup.txt has no readable memory.events oom_kill count")
    peak = cg.get("memory.peak", "")
    if not peak.isdigit():
        missing.append(f"{phase}: cgroup.txt has no readable memory.peak")
    mem_max = cg.get("memory.max", "")
    if requested != "none":
        want = docker_bytes(requested)
        if want is None or mem_max != str(want):
            missing.append(f"{phase}: memory.max {mem_max or 'missing'} is not the requested {requested}")
    killed = oom_flag == "true" or (oom_kill.isdigit() and oom_kill != "0")

    def mib(v: str) -> str:
        return f"{int(v) / 1048576:.0f} MiB" if v.isdigit() else (v or "n/a")

    return (f"{phase}: limit {mib(mem_max)}, cgroup peak {mib(peak)}, "
            f"oom_kill events {oom_kill or 'n/a'}, OOMKilled {oom_flag or 'n/a'}, "
            f"exit code {st.get('exit_code', 'n/a')}"), killed, missing


def read_labels(path: Path) -> dict[str, tuple[str, str]]:
    out = {}
    if path.exists():
        for line in path.read_text(encoding="utf-8").splitlines():
            f = line.split("\t")
            if f[0] == "event" and len(f) == 4:
                out[f[1]] = (f[2], f[3])
    return out


def read_levels(path: Path) -> dict[str, str]:
    """country_code -> levels, from run.sh's boundary_sources.tsv dump."""
    out = {}
    if path.exists():
        lines = path.read_text(encoding="utf-8").splitlines()
        for f in (l.split("\t") for l in lines[1:]):
            if len(f) >= 3 and len(f[0]) == 2:
                out[f[0]] = f[2]
    return out


def lost_country_lines(out: Path) -> list[str]:
    p = out / "lost-country.tsv"
    if not p.exists():
        return []
    rows = [l.split("\t") for l in p.read_text(encoding="utf-8").splitlines()[1:] if l.count("\t") == 3]
    lines = ["", "## Events that lost their country: distance to the nearest country outlines", "",
             "From lost-country.tsv (run.sh). The distances are measured; whether a point is on land or water is "
             "**not** (there is no land mask in this bench), so any land/water reading of these rows is unverified.",
             "", "| source_id | lon, lat | nearest outlines |", "|---|---|---|"]
    lines += [f"| {r[0]} | {r[1]}, {r[2]} | {r[3]} |" for r in rows]
    return lines


def equivalence_summary(out: Path) -> list[str]:
    """Task 4.3: every changed event by category; every country change listed
    with the units its geometry touches (changed-events.tsv, from run.sh)."""
    before, after = read_labels(out / "before.tsv"), read_labels(out / "after.tsv")
    detail = {}
    p = out / "changed-events.tsv"
    if p.exists():
        for r in csv.reader(p.open(encoding="utf-8"), delimiter="\t"):
            if len(r) == 9 and r[0] != "id":
                detail[r[0]] = r
    cats: dict[str, int] = {}
    moved = []
    for i, (bc, bs) in before.items():
        if i not in after or after[i] == (bc, bs):
            continue
        ac, as_ = after[i]
        if bc == ac:
            cat = (f"same country ({bc}), state <null> -> named" if bs == "<null>"
                   else f"same country ({bc}), state {bs} -> {as_}")
        elif bc == "Cote d'Ivoire" and ac == "Côte d'Ivoire":
            cat = "Cote d'Ivoire renamed Côte d'Ivoire (the manifest's name; 000012 had the unaccented form)"
        elif bc == "<null>":
            cat = f"<null> -> {ac}"
        elif ac == "<null>":
            cat = f"{bc} -> <null>"
        else:
            cat = f"{bc} -> {ac}"
        if bc != ac and not cat.startswith("Cote"):
            moved.append((i, bc, bs, ac, as_))
        cats[cat] = cats.get(cat, 0) + 1
    lines = ["# Equivalence after loading every country (task 4.3)", "",
             f"{sum(cats.values())} of {len(before)} events changed label.", "", "| changed events | category |", "|---|---|"]
    lines += [f"| {n} | {c} |" for c, n in sorted(cats.items(), key=lambda x: -x[1])]
    lines += ["", "## Every event whose country changed", "",
              "`real` is an ingested EONET event, `probe` one of equivalence-probes.sql's. Touched units are every ADM1 "
              "(code:name:area) and ADM0 its geometry intersects after the load, smallest first; the trigger takes the "
              "smallest ADM1, else the smallest ADM0. No unit touched means the point is in no country's file.", "",
              "| kind | source_id | type | lon, lat | before | after | ADM1 touched | ADM0 touched |", "|---|---|---|---|---|---|---|---|"]
    for i, bc, bs, ac, as_ in sorted(moved, key=lambda m: detail.get(m[0], [m[0], m[0]])[1]):
        d = detail.get(i, [i, "?", "?", "?", "?", "", "", "", ""])
        kind = "probe" if d[1].startswith("EQV_") else "real"
        lines.append(f"| {kind} | {d[1]} | {d[2]} | {d[3]}, {d[4]} | {bc} / {bs} | {ac} / {as_} | {d[7] or '-'} | {d[8] or '-'} |")
    return lines + lost_country_lines(out)


def mb(n: float) -> str:
    return f"{n / 1e6:.1f}"


def main(out_dir: str) -> int:
    out = Path(out_dir)
    load = read_log(out / "load" / "api.log")
    samples, hwm_kb = read_samples(out / "load" / "mem.txt")

    started = next((r for r in load if r.get("msg") == "boundary load started"), None)
    complete = next((r for r in load if r.get("msg") == "boundary load complete"), None)
    first_ingest = next((r for r in load if r.get("msg") == "ingestion: run started"), None)
    sched = next((r for r in load if r.get("msg") == "scheduler: starting"), None)
    ingest_countries = sorted({r.get("country") for r in load if r.get("msg") == "ingestion: run started"})
    failed = [r for r in load if r.get("msg") == "boundary load failed"]

    rows = []
    for r in load:
        if r.get("msg") != "boundary load committed":
            continue
        end = r["_t"]
        start = end - r["duration_ms"] / 1000
        window = [rss for t, rss in samples if start - 0.5 <= t <= end + 0.5]
        rows.append({
            "code": r["country"],
            "units": r["units"],
            "archive_bytes": r["archive_bytes"],
            "member_bytes": r["member_bytes"],
            "duration_s": round(r["duration_ms"] / 1000, 2),
            "tx_s": round(r["tx_ms"] / 1000, 2),
            "download_parse_s": round((r["duration_ms"] - r["tx_ms"]) / 1000, 2),
            "events_reenriched": r["events_reenriched"],
            "rss_peak_mb": round(max(window) / 1024, 1) if window else "",
            "samples": len(window),
        })
    with (out / "per-country.csv").open("w", encoding="utf-8", newline="") as fh:
        w = csv.DictWriter(fh, fieldnames=list(rows[0].keys()) if rows else ["code"], lineterminator="\n")
        w.writeheader()
        w.writerows(rows)

    second = read_log(out / "second" / "api.log")
    second_complete = next((r for r in second if r.get("msg") == "boundary load complete"), None)
    second_committed = [r for r in second if r.get("msg") == "boundary load committed"]
    second_failed = [r for r in second if r.get("msg") == "boundary load failed"]

    def tail(name: str, n: int) -> list[str]:
        p = out / name
        return p.read_text(encoding="utf-8", errors="replace").splitlines()[-n:] if p.exists() else ["(missing)"]

    levels = read_levels(out / "boundary_sources.tsv")
    lines = ["# Boundary-load bench", ""]
    versions = out / "versions.txt"
    if versions.exists():
        lines += ["```", versions.read_text(encoding="utf-8").strip(), "```", ""]
    if rows:
        longest_tx = max(rows, key=lambda x: x["tx_s"])
        longest = max(rows, key=lambda x: x["duration_s"])
        peak_country = max((x for x in rows if x["rss_peak_mb"] != ""), key=lambda x: x["rss_peak_mb"], default=None)
        lines += [
            f"- Countries loaded: {len(rows)}; failed: {len(failed)} "
            f"{[(r.get('country'), r.get('err')) for r in failed] if failed else ''}",
            f"- Source units loaded: {sum(x['units'] for x in rows)} (ADM1 units of the adm1 entries, plus one "
            f"outline per adm0 entry)",
            f"- admin_boundaries rows written: "
            f"{sum(x['units'] for x in rows) + sum(1 for x in rows if levels.get(x['code']) == 'adm1')} "
            f"(the source units plus one ADM0 union per adm1 entry"
            f"{'' if levels else '; boundary_sources.tsv missing, unions not counted'})",
            f"- Downloaded: {mb(sum(x['archive_bytes'] for x in rows))} MB in archives; "
            f"members parsed: {mb(sum(x['member_bytes'] for x in rows))} MB",
            f"- Longest load transaction: {longest_tx['code']} {longest_tx['tx_s']} s "
            f"(criterion {TX_CRITERION_S} s; lease TTL {LEASE_TTL_S} s); "
            f"sum of transactions {sum(x['tx_s'] for x in rows):.1f} s",
            f"- Longest country, download to commit: {longest['code']} {longest['duration_s']} s",
        ]
        if complete and started:
            lines.append(f"- First run, boundary load total: {complete['duration_ms'] / 1000:.1f} s "
                         f"(loaded {len(complete.get('loaded') or [])}, skipped {complete.get('skipped')}, "
                         f"failed {complete.get('failed')}, not reached within BOUNDARY_RUN_BUDGET "
                         f"{complete.get('not_reached')})")
        if first_ingest and started:
            lines.append(f"- Ingestion started {first_ingest['_t'] - started['_t']:.1f} s after the boundary load began")
        if sched:
            lines.append(f"- Scheduler countries at start: {sched.get('countries')}; ingested this run: {ingest_countries}")
        lines.append(f"- Peak memory of the API process (VmHWM): {hwm_kb / 1024:.0f} MiB"
                     + (f"; largest per-country RSS peak {peak_country['code']} {peak_country['rss_peak_mb']} MiB"
                        if peak_country else ""))
    else:
        lines.append("- No country was loaded (see load/api.log)")
    if second_complete:
        lines.append(f"- Second start (no internet): loaded {second_complete.get('loaded')}, skipped "
                     f"{second_complete.get('skipped')}, deferred {second_complete.get('deferred')}, failed "
                     f"{second_complete.get('failed')}, commits {len(second_committed)}, failures {len(second_failed)}, "
                     f"{second_complete['duration_ms']} ms")
    oom, mem_missing = [], []
    requested = requested_memory(out)
    lines += ["", "Container memory (cgroup v2; the limit applies to memory.peak, not to VmHWM):", ""]
    for phase in ("before", "load", "second"):
        text, killed, missing = phase_memory(out, phase, requested)
        lines.append(f"- {text}")
        if killed:
            oom.append(phase)
        mem_missing += missing
    # Task 4.6: archives are streamed to BOUNDARY_TMP_DIR, one at a time, and
    # removed after each country. Fail-closed once the harness records it.
    disk = read_disk(out / "load" / "disk.txt")
    tmp_left = {ph: read_kv(out / ph / "tmpdir.txt").get("tmp_files") for ph in ("load", "second")}
    disk_problems = []
    if disk is not None:
        largest = max(rows, key=lambda x: x["archive_bytes"]) if rows else None
        if not disk:
            disk_problems.append("load/disk.txt has no readable BOUNDARY_TMP_DIR size")
        else:
            lines += ["", f"- Peak BOUNDARY_TMP_DIR size (du, sampled every 0.25 s): {max(disk) / 1024:.1f} MiB"
                      + (f"; largest archive {largest['code']} {mb(largest['archive_bytes'])} MB" if largest else "")]
        lines.append(f"- Files left in BOUNDARY_TMP_DIR after the load: {tmp_left['load']}; "
                     f"after the second start: {tmp_left['second']}")
        for ph, v in tmp_left.items():
            if v != "0":
                disk_problems.append(f"{ph}: BOUNDARY_TMP_DIR not empty afterwards ({v})")
    overlaps = out / "overlaps.tsv"
    if overlaps.exists():
        lines += ["", "Cross-country ADM1 overlaps over 100 km2 (disputed areas):", "", "```",
                  *overlaps.read_text(encoding="utf-8").splitlines(), "```"]
    lines += ["", "Equivalence (task 4.3):", "", "```", *tail("equivalence.txt", 3), "```",
              "", "Spot check (task 4.4):", "", "```", *tail("spot-check.txt", 1), "```", ""]
    lines += ["| code | units | archive MB | member MB | download+parse s | tx s | total s | re-enriched | RSS peak MiB |",
              "|---|---|---|---|---|---|---|---|---|"]
    for x in rows:
        lines.append(f"| {x['code']} | {x['units']} | {mb(x['archive_bytes'])} | {mb(x['member_bytes'])} | "
                     f"{x['download_parse_s']} | {x['tx_s']} | {x['duration_s']} | {x['events_reenriched']} | {x['rss_peak_mb']} |")
    # No trailing whitespace: `git diff --check` runs over the committed reports.
    lines = [ln.rstrip() for ln in lines]
    (out / "summary.md").write_text("\n".join(lines) + "\n", encoding="utf-8")
    (out / "equivalence-summary.md").write_text(
        "\n".join(ln.rstrip() for ln in equivalence_summary(out)) + "\n", encoding="utf-8")
    table = next(i for i, l in enumerate(lines) if l.startswith("| code |"))
    print("\n".join(lines[:table]))

    problems = []
    if failed:
        problems.append(f"{len(failed)} country load(s) failed")
    if complete is None:
        problems.append("the load phase never logged 'boundary load complete'")
    if second_complete is None:
        problems.append("the second start never logged 'boundary load complete'")
    elif second_committed or second_failed or second_complete.get("loaded") or second_complete.get("deferred") \
            or second_complete.get("failed"):
        problems.append("the second start did more than skip")
    if oom:
        problems.append(f"the API was OOM-killed in phase(s) {', '.join(oom)}")
    problems += [f"memory evidence missing: {m}" for m in mem_missing]
    problems += disk_problems
    for pr in problems:
        print(f"FAIL  {pr}")
    return 1 if problems else 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1] if len(sys.argv) > 1 else "."))
