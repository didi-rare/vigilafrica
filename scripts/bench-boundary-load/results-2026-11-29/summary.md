# Boundary-load bench

```
bench_id=c5
after=78babe52bedf090e02127de0404c6aa81d3f96ba
before=origin/development 8a464dad72b2885898f211425e65a0611b848b90
postgis_image=postgis/postgis:15-3.4
host=MINGW64_NT-10.0-26300 3.6.10-5a1665c8.x86_64 x86_64; docker 29.9.3; cpus 20; mem 16596697088
```

- Countries loaded: 54; failed: 0 
- Source units loaded: 621 (ADM1 units of the adm1 entries, plus one outline per adm0 entry)
- admin_boundaries rows written: 665 (the source units plus one ADM0 union per adm1 entry)
- Downloaded: 765.5 MB in archives; members parsed: 186.3 MB
- Longest load transaction: SC 6.52 s (criterion 150 s; lease TTL 300 s); sum of transactions 67.6 s
- Longest country, download to commit: ZM 18.2 s
- First run, boundary load total: 294.9 s (loaded 54, skipped 1, failed None, not reached within BOUNDARY_RUN_BUDGET None)
- Ingestion started 294.9 s after the boundary load began
- Scheduler countries at start: 2; ingested this run: ['GH', 'NG']
- Peak memory of the API process (VmHWM): 539 MiB; largest per-country RSS peak ZW 537.8 MiB
- Second start (no internet): loaded None, skipped 55, deferred None, failed None, commits 0, failures 0, 3 ms

Equivalence (task 4.3):

```
  9ac3709d-a207-4a05-a18c-f1307a71b0c8  Cameroon | <null>  ->  Cameroon | East
== 10922 events unchanged, 5783 changed, 0 added since the first snapshot, 0 removed
RESULT: CHANGED
```

Spot check (task 4.4):

```
RESULT: 42 passed (ISO name or alias), 2 coverage-only exception(s) (LY TN), 0 failed
```

| code | units | archive MB | member MB | download+parse s | tx s | total s | re-enriched | RSS peak MiB |
|---|---|---|---|---|---|---|---|---|
| AO | 18 | 6.4 | 3.2 | 4.89 | 1.36 | 6.25 | 0 | 41.4 |
| BF | 17 | 22.9 | 10.3 | 3.55 | 4.01 | 7.55 | 1216 | 110.2 |
| BI | 1 | 0.0 | 0.0 | 1.17 | 0.03 | 1.2 | 0 | 92.2 |
| BJ | 12 | 0.2 | 0.1 | 2.63 | 0.37 | 3.0 | 1614 | 92.9 |
| BW | 1 | 1.8 | 1.8 | 1.45 | 0.27 | 1.72 | 0 | 93.2 |
| CD | 26 | 25.5 | 4.2 | 9.05 | 1.68 | 10.73 | 456 | 89.4 |
| CF | 20 | 2.4 | 0.7 | 2.05 | 0.49 | 2.54 | 504 | 89.8 |
| CG | 12 | 0.5 | 0.4 | 1.26 | 0.15 | 1.42 | 0 | 90.0 |
| CI | 33 | 13.5 | 2.5 | 2.54 | 1.04 | 3.58 | 769 | 90.8 |
| CM | 10 | 11.0 | 2.2 | 2.3 | 1.91 | 4.21 | 6243 | 93.7 |
| CV | 22 | 19.5 | 14.0 | 3.41 | 4.18 | 7.59 | 0 | 115.1 |
| DJ | 1 | 0.0 | 0.0 | 0.54 | 0.02 | 0.56 | 0 | 105.5 |
| DZ | 48 | 5.6 | 2.7 | 4.47 | 1.27 | 5.75 | 0 | 111.0 |
| EG | 27 | 16.9 | 5.7 | 3.11 | 1.82 | 4.93 | 0 | 91.1 |
| EH | 4 | 1.4 | 1.3 | 1.53 | 0.36 | 1.89 | 0 | 91.1 |
| ER | 6 | 3.9 | 2.9 | 1.98 | 1.04 | 3.03 | 0 | 42.2 |
| ET | 15 | 23.8 | 1.2 | 6.66 | 0.39 | 7.05 | 0 | 73.6 |
| GA | 1 | 0.1 | 0.1 | 0.59 | 0.03 | 0.62 | 0 | 73.4 |
| GH | 16 | 3.3 | 0.9 | 1.95 | 1.69 | 3.65 | 3056 | 73.5 |
| GM | 8 | 1.2 | 0.3 | 1.53 | 0.08 | 1.61 | 0 | 73.1 |
| GN | 8 | 2.4 | 0.4 | 1.81 | 0.17 | 1.98 | 0 | 31.4 |
| GQ | 7 | 18.8 | 7.1 | 4.72 | 2.03 | 6.75 | 0 | 79.1 |
| GW | 9 | 0.7 | 0.2 | 1.31 | 0.09 | 1.4 | 0 | 82.0 |
| KE | 47 | 7.0 | 4.2 | 2.46 | 1.36 | 3.82 | 0 | 82.7 |
| KM | 3 | 0.7 | 0.5 | 1.33 | 0.17 | 1.5 | 0 | 48.7 |
| LR | 15 | 2.5 | 0.8 | 2.14 | 0.25 | 2.39 | 0 | 48.7 |
| LS | 1 | 0.8 | 0.8 | 0.62 | 0.13 | 0.75 | 0 | 36.2 |
| LY | 3 | 0.5 | 0.3 | 1.34 | 0.09 | 1.43 | 0 | 30.0 |
| MA | 10 | 2.1 | 1.4 | 1.82 | 0.45 | 2.27 | 0 | 37.0 |
| MG | 1 | 3.2 | 3.2 | 0.87 | 1.61 | 2.47 | 0 | 42.6 |
| ML | 20 | 0.7 | 0.5 | 2.98 | 0.7 | 3.68 | 1567 | 46.4 |
| MR | 15 | 2.0 | 0.4 | 1.86 | 0.17 | 2.03 | 0 | 46.6 |
| MU | 1 | 0.4 | 0.4 | 0.51 | 0.09 | 0.6 | 0 | 47.2 |
| MW | 3 | 63.7 | 9.2 | 7.66 | 2.83 | 10.48 | 0 | 208.8 |
| MZ | 11 | 61.3 | 6.6 | 9.74 | 2.3 | 12.04 | 0 | 209.6 |
| NA | 14 | 3.1 | 2.1 | 1.47 | 0.59 | 2.06 | 0 | 228.3 |
| NE | 8 | 1.6 | 0.2 | 1.26 | 0.68 | 1.94 | 3332 | 233.0 |
| RW | 1 | 3.3 | 3.3 | 0.79 | 2.52 | 3.3 | 0 | 252.7 |
| SC | 1 | 20.7 | 20.7 | 2.29 | 6.52 | 8.81 | 0 | 261.3 |
| SD | 19 | 1.2 | 0.9 | 3.31 | 0.24 | 3.55 | 0 | 148.5 |
| SL | 5 | 11.2 | 1.3 | 2.87 | 0.54 | 3.4 | 0 | 148.6 |
| SN | 14 | 23.6 | 7.1 | 4.29 | 1.86 | 6.15 | 0 | 148.6 |
| SO | 18 | 2.4 | 0.4 | 1.68 | 0.14 | 1.82 | 0 | 105.3 |
| SS | 10 | 2.9 | 1.0 | 1.79 | 0.32 | 2.11 | 0 | 105.3 |
| ST | 7 | 0.1 | 0.3 | 1.54 | 0.14 | 1.68 | 0 | 80.1 |
| SZ | 4 | 3.5 | 1.0 | 2.07 | 0.26 | 2.33 | 0 | 32.1 |
| TD | 23 | 0.1 | 0.1 | 1.83 | 0.34 | 2.17 | 1152 | 32.1 |
| TG | 5 | 1.8 | 0.1 | 1.47 | 0.26 | 1.73 | 798 | 25.4 |
| TN | 6 | 54.8 | 5.5 | 6.95 | 1.5 | 8.46 | 0 | 148.2 |
| TZ | 1 | 11.5 | 11.5 | 2.23 | 6.41 | 8.63 | 0 | 148.4 |
| UG | 4 | 37.4 | 2.6 | 6.63 | 0.67 | 7.3 | 0 | 148.8 |
| ZA | 9 | 93.5 | 20.0 | 12.06 | 5.16 | 17.21 | 0 | 427.1 |
| ZM | 10 | 123.0 | 10.5 | 15.44 | 2.77 | 18.2 | 0 | 490.8 |
| ZW | 10 | 43.0 | 7.2 | 5.29 | 2.03 | 7.31 | 0 | 537.8 |
