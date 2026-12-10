# Local continental-ingestion run, 2026-11-30

**Exploratory, not the acceptance measurement (task 5.11 stays open).** One
home machine and connection, three one-minute runs, one of them during an
EONET outage, on the code before the review of the continental ingestion PR
(no run budget, no EONET breaker, the country cap on fetching and storing
only). The acceptance measurement is the 24-hour staging run. What it does
show: the memory peak under the staging limit, the boundary load's behaviour
on a slow connection, and a steady-state run's request counts.

`run-local.sh` at 00ae3dd (`versions.txt`): the API image under the staging
memory limit (1 GiB hard, no swap, `GOMEMLIMIT=768MiB`), a throwaway PostGIS
15-3.4, the full boundary load from HDX and geoBoundaries, then one-minute
ingestion runs against real EONET and GDACS, until three runs had finished
(a fourth had started and was stopped with the container).

How this directory was produced:

- `summary.md`, `per-run.csv`, `per-country.csv`: `report.py --csv runs.csv`
  over the window the script recorded, [17:06:52, 18:08:30) UTC. The first
  attempt ran inside `run-local.sh`; `memory.py` then failed on a timestamp
  bug (the fractional-second parser swallowed the UTC offset's digits; fixed
  in both scripts with a regression test), which stopped the script before
  its last steps. The reports were regenerated with the fixed `report.py`.
- `memory.md`: `memory.py` over `mem.txt` and `api.log` (in `raw.tar.gz`).
- `upstream.txt`: the script's greps, run by hand over `api.log`.
- `health-query-year.txt`: `health-query-year.sql` run on a second throwaway
  PostGIS migrated by the same image (`INGEST_INTERVAL_MIN=0`, NG/GH ADM1 rows
  from the migrations only), because the first database had been removed.
  `run-local.sh` now runs it before the reports, while its database is up.
- `endpoints.txt`: `/health` and `/ready` at the end of the window (no timing:
  the script records `time_total` since this run).
- `health-query-year-000021.txt` (added with the review fixes): the rewritten
  `health-query-year.sql` on a throwaway PostGIS with migrations 000001-000021
  applied by psql. The bounded query: p50 1.2 ms, p99 1.8 ms over 500
  executions at 402,960 rows; the `DISTINCT ON` it replaced: p50 89 ms, p99
  107 ms (`health-query-year.txt` above measured it once at 117 ms). The
  last section times the same query with the partial index of the proposed
  migration 000021 dropped, on migration 000007's index alone: p50 1.1 ms,
  p99 1.8 ms. Migration 000021 was dropped for that reason; the query runs on
  000007's index.

What happened during the window:

- **Boundary load** (startup run): 1,285.5 s on a home connection. 52 entries
  loaded; ZA and ZM failed with `read boundary archive: context deadline
  exceeded` (the 3-minute download timeout) and were recorded **transient**
  (retry after 60 minutes, not 24 hours); ZW was not reached within the
  20-minute `BOUNDARY_RUN_BUDGET` and loaded at the start of run 2. So run 1
  ingested 43 countries and runs 2 and 3 ingested 44 (ZA and ZM not loaded,
  hence not ingested; `/health` `boundaries.not_ingested` = `[ZA, ZM]`).
- **Run 1 (EONET down)**: EONET answered HTTP 500 to every request from at least
  17:07 to 17:52 UTC (seen independently with curl and a density script). 42
  of 43 countries failed after two transient retries each (3 EONET requests
  per country, 130 in the run), about 33 s per country, 1,499 s in all; the
  last country succeeded once EONET recovered. `/ready` stayed 200 at the end
  because not every country's last run had failed (P2).
- **Run 2 (EONET recovering)**: 44 countries, all success, 681 s: EONET
  answered slowly (25 to 35 s per country for the two requests).
- **Run 3 (steady state)**: 44 countries, all success, 100.6 s, 88 EONET
  requests, 14 GDACS requests, 3,066 events fetched (boxes overlap, so an
  event is counted once per box), 3,064 stored.
- No EONET 429 or 503 (`eonet_rate_limited_retries 0`); 87 transient retries,
  84 of them in run 1. No country was degraded by GDACS (0 of 134
  country-runs); the most GDACS requests in one country-run was 5 (CD).
