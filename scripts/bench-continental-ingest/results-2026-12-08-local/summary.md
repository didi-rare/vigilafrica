# Continental ingestion measurement

Source: ingestion_runs started in [2026-12-08T07:02:19+00:00, 2026-12-08T07:06:36+00:00)

- Scheduler runs: **3**; country-runs: **6** (6 completed); rows with no scheduler run recorded (before migration 000020): 0
- **Degraded country-runs: 0 of 6 = 0.0%** (acceptance: under 10% over 24 hours on staging); failed: 0 (0.0%)
- Countries per run: min 2, median 2, max 2
- Run wall time (s), first country start to last country end: min 3.9, median 6.7, max 7.8
- EONET requests per run: min 4, median 4, max 4
- GDACS requests per run: min 0, median 0, max 0
- Events fetched per run: min 83, median 83, max 83; stored: min 82, median 82, max 82
- Gap from a run's end to the next run's start (s): min 53.3, median 56.65, max 60
- Longest country-run: NG 5.1 s (lease TTL 300 s; per-country cap 240 s)
- Most GDACS requests in one country-run: GH 0 (per-country allowance 60)
- Country-runs longer than the lease: 0; runs that started before the previous one ended: 0

## Per run

| started | countries | first | wall s | EONET | GDACS | fetched | stored | success | degraded | failure | running | longest country s | gap to next s |
|---|---:|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| 2026-12-08 07:04:19 | 2 | GH | 7.8 | 4 | 0 | 83 | 82 | 2 | 0 | 0 | 0 | 4.75 | 60.0 |
| 2026-12-08 07:05:27 | 2 | NG | 6.7 | 4 | 0 | 83 | 82 | 2 | 0 | 0 | 0 | 5.1 | 53.3 |
| 2026-12-08 07:06:27 | 2 | GH | 3.9 | 4 | 0 | 83 | 82 | 2 | 0 | 0 | 0 | 1.6 | None |

## Per country

| country | runs | success | degraded | failure | running | mean s | max s | EONET mean | EONET max | GDACS mean | GDACS max | GDACS total | fetched mean | stored mean |
|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| GH | 3 | 3 | 0 | 0 | 0 | 1.42 | 2.06 | 2 | 2 | 0 | 0 | 0 | 30 | 30 |
| NG | 3 | 3 | 0 | 0 | 0 | 3.71 | 5.1 | 2 | 2 | 0 | 0 | 0 | 53 | 52 |
