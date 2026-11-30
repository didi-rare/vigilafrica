#!/usr/bin/env python3
"""Memory of the API during a local continental-ingestion run (run-local.sh).

    python -I scripts/bench-continental-ingest/memory.py OUT_DIR

Reads OUT_DIR/api.log (the API's JSON log; or raw.tar.gz when the log was
archived), OUT_DIR/mem.txt (epoch seconds, VmRSS kB, VmHWM kB every 0.25 s),
cgroup.txt and container-state.txt, and writes OUT_DIR/memory.md:

  - the boundary-load phase: from the start to the first "scheduler:
    ingestion started" (the startup run loads every manifest entry first);
  - each ingestion run: from its "ingestion started" to its "ingestion
    finished", peak VmRSS sampled inside it (whole-second placement);
  - the process high-water mark (VmHWM) and the cgroup's memory.peak, which
    is what the container limit is enforced on, and whether it was OOM-killed.

Stdlib only.
"""

from __future__ import annotations

import io
import itertools
import json
import sys
import tarfile
from datetime import datetime
from pathlib import Path


def ts(s: str) -> float:
    s = s.replace("Z", "+00:00")
    if "." in s:
        head, rest = s.split(".", 1)
        # the leading digits only: the offset after them is not part of the fraction
        frac = "".join(itertools.takewhile(str.isdigit, rest))
        s = f"{head}.{frac[:6]}{rest[len(frac):]}"
    return datetime.fromisoformat(s).timestamp()


def read_text(out: Path, name: str) -> str:
    p = out / name
    if p.is_file():
        return p.read_text(encoding="utf-8", errors="replace")
    raw = out / "raw.tar.gz"
    if raw.is_file():
        with tarfile.open(raw) as t:
            return t.extractfile(name).read().decode("utf-8", errors="replace")
    raise SystemExit(f"{name} not found in {out}")


def main(out: Path) -> int:
    events = []
    for line in read_text(out, "api.log").splitlines():
        if not line.startswith("{"):
            continue
        try:
            d = json.loads(line)
        except json.JSONDecodeError:
            continue
        if d.get("msg") in ("scheduler: ingestion started", "scheduler: ingestion complete"):
            events.append((ts(d["time"]), d["msg"], d))
    samples = []
    for line in read_text(out, "mem.txt").splitlines():
        parts = line.split()
        if len(parts) == 3 and all(p.isdigit() for p in parts):
            samples.append((int(parts[0]), int(parts[1]), int(parts[2])))
    if not samples:
        raise SystemExit("no memory samples")

    def peak(t0: float, t1: float) -> float | None:
        vals = [rss for (t, rss, _) in samples if int(t0) <= t <= int(t1) + 1]
        return max(vals) / 1024 if vals else None

    starts = [e for e in events if e[1] == "scheduler: ingestion started"]
    ends = [e for e in events if e[1] == "scheduler: ingestion complete"]
    lines = ["# API memory during the local continental-ingestion run", ""]
    if starts:
        load_peak = peak(samples[0][0], starts[0][0])
        lines.append(f"- Boundary-load phase (start to the first ingestion): peak VmRSS {load_peak:.1f} MiB")
    lines += ["", "| run | countries | duration s | EONET | GDACS | success | degraded | failure | peak VmRSS MiB |",
              "|---:|---:|---:|---:|---:|---:|---:|---:|---:|"]
    ingest_peaks = []
    for i, (s, e) in enumerate(zip(starts, ends), 1):
        p = peak(s[0], e[0])
        if p is not None:
            ingest_peaks.append(p)
        d = e[2]
        lines.append(f"| {i} | {d.get('countries')} | {d.get('duration_ms', 0) / 1000:.1f} | {d.get('eonet_requests')} | "
                     f"{d.get('gdacs_requests')} | {d.get('success')} | {d.get('degraded')} | {d.get('failure')} | "
                     f"{'n/a' if p is None else f'{p:.1f}'} |")
    hwm = max(h for (_, _, h) in samples) / 1024
    lines += ["", f"- Peak VmRSS during ingestion runs: {max(ingest_peaks):.1f} MiB" if ingest_peaks else "",
              f"- Process high-water mark (VmHWM, whole run, boundary load included): {hwm:.1f} MiB", ""]
    lines.append("cgroup (container) figures:")
    lines.append("")
    lines += ["    " + l for l in read_text(out, "cgroup.txt").splitlines()]
    lines.append("")
    lines += ["    " + l for l in read_text(out, "container-state.txt").splitlines()]
    (out / "memory.md").write_text("\n".join(lines) + "\n", encoding="utf-8")
    print((out / "memory.md").read_text(encoding="utf-8"))
    return 0


if __name__ == "__main__":
    if len(sys.argv) != 2:
        raise SystemExit(__doc__)
    sys.exit(main(Path(sys.argv[1])))
