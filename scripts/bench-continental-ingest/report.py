#!/usr/bin/env python3
"""Measure continental ingestion: per run and per country (feature-continental-
coverage task 5.11).

Reads ingestion_runs, where every country run records its times, status,
events fetched and stored, the EONET and GDACS requests it issued and the
start of the scheduler run it belonged to (migration 000020), and reports:

  per run      wall time, countries, EONET and GDACS requests, events
               fetched and stored, statuses, and the gap to the next run
  per country  country-runs, statuses, run time, EONET and GDACS requests
  overall      the share of degraded country-runs (acceptance: under 10% over
               24 hours on staging), run time and request counts, and whether
               any country came near the scheduler lease or a run overlapped
               the next tick

Three ways in. Stdlib only; run with `python -I`.

  # A read-only DSN; psql must be on PATH (or pass --psql).
  python -I report.py --dsn "$DSN" --since 2026-12-01T00:00:00Z --hours 24 --out DIR

  # A psql command instead of a DSN, for example on the VPS:
  python -I report.py --psql "docker exec -i vigilafrica-postgres-staging psql -U vigil -d vigil" \\
      --since 2026-12-01T00:00:00Z --hours 24 --out DIR

  # An export made earlier (DIR/runs.csv from either of the above):
  python -I report.py --csv DIR/runs.csv --out DIR2

  # Only a base URL (no database access): polls /health every few minutes for
  # the window and counts the country-runs it sees. /health redacts run times
  # and carries no request counts, so this mode reports statuses and the
  # degraded share only.
  python -I report.py --base-url https://api.staging.vigilafrica.org --hours 24 \\
      --poll-minutes 5 --out DIR

The query runs in a READ ONLY transaction, so even a DSN that can write
writes nothing. Rows started inside [since, until) are counted; a country run
still 'running' is listed as running, not as a failure. Rows written before
migration 000020 have no scheduler run or request counts and are grouped as
"(unrecorded)".

--check exits 1 when the degraded share is 10% or more, a country run took
longer than the lease (300 s), a run started before the previous one ended, or
a completed country run written after migration 000020 lacks its metrics (the
completion writes them in the same statement, so a gap is a defect). "After
000020" is from the first row that has metrics, or from --metrics-since; with
no row carrying metrics, every completed row is missing.
"""

from __future__ import annotations

import argparse
import csv
import io
import itertools
import json
import shlex
import statistics
import subprocess
import sys
import time
import urllib.request
from collections import defaultdict
from datetime import datetime, timedelta, timezone
from pathlib import Path

LEASE_TTL_S = 300
DEGRADED_CRITERION = 0.10
COLUMNS = [
    "id", "country_code", "started_at", "completed_at", "status", "events_fetched", "events_stored",
    "eonet_requests", "gdacs_requests", "scheduler_run_started_at", "error",
]

QUERY = """
SET default_transaction_read_only = on;
COPY (
  SELECT id, country_code, started_at, completed_at, status, events_fetched, events_stored,
         eonet_requests, gdacs_requests, scheduler_run_started_at, error
  FROM ingestion_runs
  WHERE started_at >= '{since}'::timestamptz AND started_at < '{until}'::timestamptz
  ORDER BY started_at, id
) TO STDOUT WITH (FORMAT csv, HEADER true);
"""


def parse_ts(s: str) -> datetime | None:
    s = (s or "").strip()
    if not s:
        return None
    s = s.replace(" ", "T", 1)
    if s.endswith("Z"):
        s = s[:-1] + "+00:00"
    # psql prints +00 rather than +00:00
    if len(s) >= 3 and s[-3] in "+-" and s[-2:].isdigit():
        s = s + ":00"
    # fromisoformat before 3.11 accepts at most 6 fractional digits
    if "." in s:
        head, rest = s.split(".", 1)
        # the leading digits only: the offset after them is not part of the fraction
        frac = "".join(itertools.takewhile(str.isdigit, rest))
        tz = rest[len(frac):]
        s = f"{head}.{frac[:6].ljust(6, '0')}{tz}"
    dt = datetime.fromisoformat(s)
    if dt.tzinfo is None:
        dt = dt.replace(tzinfo=timezone.utc)
    return dt


def to_int(s: str) -> int | None:
    s = (s or "").strip()
    return int(s) if s else None


def validate_window(since: str, until: str) -> None:
    for v in (since, until):
        try:
            ok = parse_ts(v) is not None and "'" not in v
        except ValueError:
            ok = False
        if not ok:
            raise SystemExit(f"not a timestamp: {v!r}")


def export_runs(psql: list[str], since: str, until: str) -> str:
    validate_window(since, until)
    sql = QUERY.format(since=since, until=until)
    out = subprocess.run(psql + ["-X", "-q", "-v", "ON_ERROR_STOP=1"], input=sql, capture_output=True,
                         text=True, check=False)
    if out.returncode != 0:
        raise SystemExit(f"psql failed ({out.returncode}): {out.stderr.strip()}")
    return out.stdout


def read_runs(text: str) -> list[dict]:
    rows = []
    for r in csv.DictReader(io.StringIO(text)):
        missing = [c for c in COLUMNS if c not in r]
        if missing:
            raise SystemExit(f"export lacks columns {missing}; is migration 000020 applied?")
        started, completed = parse_ts(r["started_at"]), parse_ts(r["completed_at"])
        rows.append({
            "id": int(r["id"]),
            "country": r["country_code"],
            "started": started,
            "completed": completed,
            "status": r["status"],
            "fetched": to_int(r["events_fetched"]) or 0,
            "stored": to_int(r["events_stored"]) or 0,
            "eonet": to_int(r["eonet_requests"]),
            "gdacs": to_int(r["gdacs_requests"]),
            "batch": parse_ts(r["scheduler_run_started_at"]),
            "duration": (completed - started).total_seconds() if started and completed else None,
            "error": r.get("error") or "",
        })
    return rows


def pct(n: int, d: int) -> str:
    return f"{100.0 * n / d:.1f}%" if d else "n/a"


def spread(values: list[float]) -> str:
    vals = [v for v in values if v is not None]
    if not vals:
        return "n/a"
    return f"min {min(vals):g}, median {statistics.median(vals):g}, max {max(vals):g}"


def missing_metrics(rows: list[dict], since: datetime | None = None) -> list[dict]:
    """Completed rows started at or after `since` that lack a scheduler run or
    a request count. `since` defaults to the first row that has metrics; when
    no row has any, every completed row counts as missing: that is total
    loss, not "nothing to check" (a window from before migration 000020 is
    not one --check applies to)."""
    def lacks(r: dict) -> bool:
        return r["status"] != "running" and (r["batch"] is None or r["eonet"] is None or r["gdacs"] is None)

    if since is None:
        recorded = [r["started"] for r in rows if r["batch"] is not None and r["started"] is not None]
        if not recorded:
            return [r for r in rows if lacks(r)]
        since = min(recorded)
    return [r for r in rows if lacks(r) and r["started"] is not None and r["started"] >= since]


def summarise(rows: list[dict], metrics_since: datetime | None = None) -> dict:
    runs: dict = defaultdict(list)
    countries: dict = defaultdict(list)
    for r in rows:
        runs[r["batch"]].append(r)
        countries[r["country"]].append(r)

    per_run = []
    for batch in sorted((b for b in runs if b is not None)):
        rs = runs[batch]
        ends = [r["completed"] for r in rs if r["completed"]]
        end = max(ends) if ends else None
        statuses = defaultdict(int)
        for r in rs:
            statuses[r["status"]] += 1
        per_run.append({
            "scheduler_run_started_at": batch,
            "countries": len(rs),
            "first_country": min(rs, key=lambda r: r["started"])["country"],
            "ended_at": end,
            "wall_s": round((end - batch).total_seconds(), 1) if end else None,
            "eonet_requests": sum(r["eonet"] or 0 for r in rs),
            "gdacs_requests": sum(r["gdacs"] or 0 for r in rs),
            "events_fetched": sum(r["fetched"] for r in rs),
            "events_stored": sum(r["stored"] for r in rs),
            "success": statuses["success"],
            "degraded": statuses["degraded"],
            "failure": statuses["failure"],
            "running": statuses["running"],
            "longest_country_s": max((r["duration"] for r in rs if r["duration"] is not None), default=None),
        })
    for cur, nxt in zip(per_run, per_run[1:]):
        cur["gap_to_next_s"] = (round((nxt["scheduler_run_started_at"] - cur["ended_at"]).total_seconds(), 1)
                                if cur["ended_at"] else None)
    if per_run:
        per_run[-1]["gap_to_next_s"] = None

    per_country = []
    for code in sorted(countries):
        rs = countries[code]
        st = defaultdict(int)
        for r in rs:
            st[r["status"]] += 1
        durs = [r["duration"] for r in rs if r["duration"] is not None]
        eon = [r["eonet"] for r in rs if r["eonet"] is not None]
        gd = [r["gdacs"] for r in rs if r["gdacs"] is not None]
        per_country.append({
            "country": code,
            "runs": len(rs),
            "success": st["success"], "degraded": st["degraded"], "failure": st["failure"], "running": st["running"],
            "mean_s": round(statistics.mean(durs), 2) if durs else None,
            "max_s": round(max(durs), 2) if durs else None,
            "eonet_mean": round(statistics.mean(eon), 2) if eon else None,
            "eonet_max": max(eon) if eon else None,
            "gdacs_mean": round(statistics.mean(gd), 2) if gd else None,
            "gdacs_max": max(gd) if gd else None,
            "gdacs_total": sum(gd) if gd else None,
            "fetched_mean": round(statistics.mean(r["fetched"] for r in rs), 2),
            "stored_mean": round(statistics.mean(r["stored"] for r in rs), 2),
        })

    completed = [r for r in rows if r["status"] != "running"]
    degraded = sum(1 for r in completed if r["status"] == "degraded")
    failed = sum(1 for r in completed if r["status"] == "failure")
    over_lease = [r for r in rows if r["duration"] is not None and r["duration"] > LEASE_TTL_S]
    overlaps = [r for r in per_run if r.get("gap_to_next_s") is not None and r["gap_to_next_s"] < 0]
    return {
        "per_run": per_run,
        "per_country": per_country,
        "unrecorded": len(runs.get(None, [])),
        "country_runs": len(rows),
        "completed": len(completed),
        "degraded": degraded,
        "failed": failed,
        "degraded_share": degraded / len(completed) if completed else None,
        "over_lease": over_lease,
        "overlaps": overlaps,
        "missing_metrics": missing_metrics(rows, metrics_since),
    }


def write_csv(path: Path, rows: list[dict]) -> None:
    if not rows:
        path.write_text("", encoding="utf-8")
        return
    with path.open("w", newline="", encoding="utf-8") as f:
        w = csv.DictWriter(f, fieldnames=list(rows[0].keys()))
        w.writeheader()
        for r in rows:
            w.writerow({k: (v.isoformat() if isinstance(v, datetime) else v) for k, v in r.items()})


def render(s: dict, source: str) -> str:
    pr, pc = s["per_run"], s["per_country"]
    lines = [
        "# Continental ingestion measurement",
        "",
        f"Source: {source}",
        "",
        f"- Scheduler runs: **{len(pr)}**; country-runs: **{s['country_runs']}** "
        f"({s['completed']} completed); rows with no scheduler run recorded (before migration 000020): {s['unrecorded']}",
        f"- **Degraded country-runs: {s['degraded']} of {s['completed']} = {pct(s['degraded'], s['completed'])}** "
        f"(acceptance: under {DEGRADED_CRITERION:.0%} over 24 hours on staging); failed: {s['failed']} "
        f"({pct(s['failed'], s['completed'])})",
    ]
    if pr:
        lines += [
            f"- Countries per run: {spread([r['countries'] for r in pr])}",
            f"- Run wall time (s), first country start to last country end: {spread([r['wall_s'] for r in pr])}",
            f"- EONET requests per run: {spread([r['eonet_requests'] for r in pr])}",
            f"- GDACS requests per run: {spread([r['gdacs_requests'] for r in pr])}",
            f"- Events fetched per run: {spread([r['events_fetched'] for r in pr])}; stored: {spread([r['events_stored'] for r in pr])}",
            f"- Gap from a run's end to the next run's start (s): {spread([r['gap_to_next_s'] for r in pr if r.get('gap_to_next_s') is not None])}",
        ]
    if pc:
        longest = max((c for c in pc if c["max_s"] is not None), key=lambda c: c["max_s"], default=None)
        gmax = max((c for c in pc if c["gdacs_max"] is not None), key=lambda c: c["gdacs_max"], default=None)
        if longest:
            lines.append(f"- Longest country-run: {longest['country']} {longest['max_s']} s (lease TTL {LEASE_TTL_S} s; "
                         f"per-country cap 240 s)")
        if gmax:
            lines.append(f"- Most GDACS requests in one country-run: {gmax['country']} {gmax['gdacs_max']} "
                         f"(per-country allowance 60)")
    lines.append(f"- Country-runs longer than the lease: {len(s['over_lease'])}; runs that started before the previous "
                 f"one ended: {len(s['overlaps'])}")
    lines += ["", "## Per run", "",
              "| started | countries | first | wall s | EONET | GDACS | fetched | stored | success | degraded | failure | running | longest country s | gap to next s |",
              "|---|---:|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|"]
    for r in pr:
        lines.append("| {} | {} | {} | {} | {} | {} | {} | {} | {} | {} | {} | {} | {} | {} |".format(
            r["scheduler_run_started_at"].strftime("%Y-%m-%d %H:%M:%S"), r["countries"], r["first_country"],
            r["wall_s"], r["eonet_requests"], r["gdacs_requests"], r["events_fetched"], r["events_stored"],
            r["success"], r["degraded"], r["failure"], r["running"],
            None if r["longest_country_s"] is None else round(r["longest_country_s"], 2), r.get("gap_to_next_s")))
    lines += ["", "## Per country", "",
              "| country | runs | success | degraded | failure | running | mean s | max s | EONET mean | EONET max | GDACS mean | GDACS max | GDACS total | fetched mean | stored mean |",
              "|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|"]
    for c in pc:
        lines.append("| " + " | ".join(str(c[k]) for k in (
            "country", "runs", "success", "degraded", "failure", "running", "mean_s", "max_s", "eonet_mean",
            "eonet_max", "gdacs_mean", "gdacs_max", "gdacs_total", "fetched_mean", "stored_mean")) + " |")
    return "\n".join(lines) + "\n"


def check_failures(s: dict) -> list[str]:
    out = []
    if s["degraded_share"] is not None and s["degraded_share"] >= DEGRADED_CRITERION:
        out.append(f"degraded share {s['degraded_share']:.1%} >= {DEGRADED_CRITERION:.0%}")
    if s["over_lease"]:
        out.append(f"{len(s['over_lease'])} country-run(s) longer than {LEASE_TTL_S} s")
    if s["overlaps"]:
        out.append(f"{len(s['overlaps'])} run(s) started before the previous one ended")
    if s["missing_metrics"]:
        ids = ", ".join(str(r["id"]) for r in s["missing_metrics"][:10])
        out.append(f"{len(s['missing_metrics'])} completed country-run(s) written after migration 000020 lack "
                   f"metrics (ids {ids})")
    return out


# ── Base URL mode ─────────────────────────────────────────────────────────────

def observe_health(doc: dict, seen: dict) -> None:
    """Record each country's (completed_at, status) from one /health body."""
    for code, run in (doc.get("last_ingestion_by_country") or {}).items():
        if run and run.get("completed_at"):
            seen[(code, run["completed_at"])] = run.get("status", "")


def poll(base_url: str, hours: float, every_min: float, sleep=time.sleep, fetch=None) -> dict:
    if fetch is None:
        def fetch(url):
            req = urllib.request.Request(url, headers={"User-Agent": "vigil-bench-continental-ingest"})
            with urllib.request.urlopen(req, timeout=30) as resp:
                return json.load(resp)
    seen: dict = {}
    polls = max(1, int(hours * 60 / every_min) + 1)
    for i in range(polls):
        try:
            observe_health(fetch(base_url.rstrip("/") + "/health"), seen)
        except Exception as exc:  # a failed poll is recorded, not fatal
            print(f"poll {i}: {exc}", file=sys.stderr)
        if i < polls - 1:
            sleep(every_min * 60)
    return seen


def render_polled(seen: dict, base_url: str, hours: float, every_min: float) -> str:
    by_status = defaultdict(int)
    by_country = defaultdict(lambda: defaultdict(int))
    for (code, _), st in seen.items():
        by_status[st] += 1
        by_country[code][st] += 1
    completed = sum(n for st, n in by_status.items() if st != "running")
    lines = [
        "# Continental ingestion measurement (base URL mode)",
        "",
        f"Source: {base_url}/health polled every {every_min:g} min for {hours:g} h. /health redacts run times "
        "and has no request counts, so this mode reports statuses only; a country-run that started and was "
        "replaced between two polls is not seen.",
        "",
        f"- Country-runs seen: {len(seen)}",
        f"- **Degraded: {by_status['degraded']} of {completed} = {pct(by_status['degraded'], completed)}**; "
        f"failed: {by_status['failure']}",
        "",
        "| country | success | degraded | failure |",
        "|---|---:|---:|---:|",
    ]
    for code in sorted(by_country):
        c = by_country[code]
        lines.append(f"| {code} | {c['success']} | {c['degraded']} | {c['failure']} |")
    return "\n".join(lines) + "\n"


def main(argv: list[str]) -> int:
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    src = ap.add_mutually_exclusive_group(required=True)
    src.add_argument("--dsn", help="read-only Postgres DSN (psql on PATH)")
    src.add_argument("--psql", help="psql command to run instead, e.g. 'docker exec -i DB psql -U u -d d'")
    src.add_argument("--csv", help="an earlier runs.csv export")
    src.add_argument("--base-url", help="API base URL; polls /health (statuses only)")
    ap.add_argument("--since", help="window start, RFC 3339 (default: now minus --hours)")
    ap.add_argument("--until", help="window end, RFC 3339 (default: since plus --hours)")
    ap.add_argument("--hours", type=float, default=24.0)
    ap.add_argument("--poll-minutes", type=float, default=5.0)
    ap.add_argument("--out", required=True, help="output directory (created)")
    ap.add_argument("--check", action="store_true", help="exit 1 when an acceptance criterion fails")
    ap.add_argument("--metrics-since", help="RFC 3339: completed rows started from here on must have metrics "
                    "(default: from the first row that has them)")
    a = ap.parse_args(argv)

    out = Path(a.out)
    out.mkdir(parents=True, exist_ok=True)

    if a.base_url:
        seen = poll(a.base_url, a.hours, a.poll_minutes)
        (out / "summary.md").write_text(render_polled(seen, a.base_url, a.hours, a.poll_minutes), encoding="utf-8")
        print((out / "summary.md").read_text(encoding="utf-8"))
        return 0

    if a.csv:
        text = Path(a.csv).read_text(encoding="utf-8")
        source = f"export {a.csv}"
    else:
        now = datetime.now(timezone.utc)
        since = parse_ts(a.since) if a.since else now - timedelta(hours=a.hours)
        until = parse_ts(a.until) if a.until else since + timedelta(hours=a.hours)
        psql = shlex.split(a.psql) if a.psql else ["psql", a.dsn]
        text = export_runs(psql, since.isoformat(), until.isoformat())
        (out / "runs.csv").write_text(text, encoding="utf-8")
        source = f"ingestion_runs started in [{since.isoformat()}, {until.isoformat()})"

    s = summarise(read_runs(text), parse_ts(a.metrics_since) if a.metrics_since else None)
    write_csv(out / "per-run.csv", s["per_run"])
    write_csv(out / "per-country.csv", s["per_country"])
    md = render(s, source)
    (out / "summary.md").write_text(md, encoding="utf-8")
    print(md)
    if a.check:
        failures = check_failures(s)
        if failures:
            print("CHECK FAILED: " + "; ".join(failures), file=sys.stderr)
            return 1
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
