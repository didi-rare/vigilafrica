# Local run of the fixed run-local.sh, 2026-12-08

**Exploratory: evidence that the fixed scripts work end to end, not a
continental measurement and not task 5.11's acceptance run.** It ingested two
countries, not 46, for the reason below.

`RUNS=3 run-local.sh` at 04a8735 plus the two `run-local.sh` fixes committed
with this directory (`versions.txt`): the API image built from that checkout
under the staging memory limit (1 GiB hard, no swap, `GOMEMLIMIT=768MiB`), a
throwaway PostGIS 15-3.4, real HDX, geoBoundaries, EONET and GDACS, a
one-minute interval. The machine was also running the API test suite in
Docker during the window, so timings are not comparable with
`results-2026-11-30-local/`.

What it shows:

- **The scripts run end to end** on the review-fixed code: the run counter
  matches the scheduler's `"scheduler: ingestion complete"` line (3 runs
  recorded), `report.py` and `memory.py` wrote their reports from the
  database and the log, and `health-query-year.txt` has no trailing blanks.
  One step still failed and is fixed in the same commit: `tar -czf
  "$OUT/raw.tar.gz"` with `OUT=C:/...` made GNU tar read `C:` as a remote
  host. `raw.tar.gz` here was made by hand with the fixed line (`cd "$OUT" &&
  tar -czf raw.tar.gz ...`), then `api.log` and `mem.txt` were removed, as the
  script does.
- **47 of the 55 manifest entries failed with HTTP 404** (`upstream.txt`,
  `health.json` `boundaries.failed`). Every failure is a `data.humdata.org`
  resource download URL; checked by hand the same morning, the AO URL answers
  404 and HDX's `resource_show` for its resource id answers "Not found",
  while the dataset id still answers (HTTP 202). **Likely:** HDX replaced the
  pinned resources; not checked for the other 46. Eight entries loaded (BI,
  BW, DJ, LS, MU, RW, SC, TZ: the eight geoBoundaries `adm0` outlines), so
  the only countries with ADM1 rows were NG and GH from the migrations, and
  each run ingested those two. This is a manifest problem outside the review
  fixes; it is recorded under task 5.11 in `tasks.md`.
- Runs: 3 scheduler runs of 2 countries, 4 EONET and 0 GDACS requests each,
  3.9 to 7.8 s, no failure, no degraded run, every completed row with its
  metrics (`report.py`: 0 rows without a scheduler run). The scheduler logged
  the run-budget warning (50 minutes is not below the one-minute interval)
  and started with `run_budget 50m0s`, `eonet_breaker 5`.
- `/health` and `/ready` 200, 1,163 bytes, 12 ms and 8 ms.
- Memory: peak VmRSS 143.7 MiB, `memory.peak` 160,342,016 bytes, no OOM kill;
  low because almost no boundaries loaded.
- `health-query-year.txt` (402,960 synthetic rows plus the run's 6): the
  bounded query p50 2.1 ms, p99 4.0 ms over 500 executions; the `DISTINCT
  ON` it replaced p50 142 ms, p99 173 ms; the bounded query on migration
  000007's index alone p99 3.4 ms. Slower than
  `results-2026-11-30-local/health-query-year-000021.txt` (p99 1.8 ms) on a
  busier machine; the order of magnitude between the two queries holds.
