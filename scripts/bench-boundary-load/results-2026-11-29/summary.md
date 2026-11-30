# Boundary-load bench

```
bench_id=c6
after=3f160b01557540f058bd02d5f1998f79159bf086
before=origin/development 8a464dad72b2885898f211425e65a0611b848b90
postgis_image=postgis/postgis:15-3.4
host=MINGW64_NT-10.0-26300 3.6.10-5a1665c8.x86_64 x86_64; docker 29.9.3; cpus 20; mem 16596701184
```

- Countries loaded: 55; failed: 0
- Source units loaded: 689 (ADM1 units of the adm1 entries, plus one outline per adm0 entry)
- admin_boundaries rows written: 736 (the source units plus one ADM0 union per adm1 entry)
- Downloaded: 855.0 MB in archives; members parsed: 203.2 MB
- Longest load transaction: SC 4.98 s (criterion 150 s; lease TTL 300 s); sum of transactions 59.7 s
- Longest country, download to commit: TN 30.28 s
- First run, boundary load total: 324.4 s (loaded 55, skipped 0, failed None, not reached within BOUNDARY_RUN_BUDGET None)
- Ingestion started 324.4 s after the boundary load began
- Scheduler countries at start: 2; ingested this run: ['GH', 'NG']
- Peak memory of the API process (VmHWM): 330 MiB; largest per-country RSS peak ZW 325.0 MiB
- Second start (no internet): loaded None, skipped 55, deferred None, failed None, commits 0, failures 0, 1 ms

Container memory (cgroup v2; the limit applies to memory.peak, not to VmHWM):

- before: not recorded (this run predates the memory-limit harness)
- load: not recorded (this run predates the memory-limit harness)
- second: not recorded (this run predates the memory-limit harness)

Equivalence (task 4.3):

```
  7a477eb9-3bef-44dc-ab3f-e6202f0b042b  Burkina Faso | <null>  ->  Burkina Faso | Tapoa
== 10922 events unchanged, 5783 changed, 0 added since the first snapshot, 0 removed
RESULT: CHANGED
```

Spot check (task 4.4):

```
RESULT: 43 passed (ISO name or alias), 3 coverage-only exception(s) (LY MG TN), 0 failed
```

| code | units | archive MB | member MB | download+parse s | tx s | total s | re-enriched | RSS peak MiB |
|---|---|---|---|---|---|---|---|---|
| AO | 18 | 6.4 | 3.2 | 4.9 | 1.32 | 6.22 | 0 | 35.2 |
| BF | 17 | 22.9 | 10.3 | 4.07 | 3.96 | 8.04 | 1216 | 89.7 |
| BI | 1 | 0.0 | 0.0 | 1.73 | 0.03 | 1.76 | 0 | 89.8 |
| BJ | 12 | 0.2 | 0.1 | 3.03 | 0.4 | 3.43 | 1614 | 90.1 |
| BW | 1 | 1.8 | 1.8 | 1.62 | 0.19 | 1.8 | 0 | 92.2 |
| CD | 26 | 25.5 | 4.2 | 5.02 | 1.54 | 6.56 | 456 | 93.9 |
| CF | 20 | 2.4 | 0.7 | 1.53 | 0.34 | 1.88 | 504 | 92.8 |
| CG | 12 | 0.5 | 0.4 | 1.39 | 0.12 | 1.5 | 0 | 97.6 |
| CI | 33 | 13.5 | 2.5 | 2.67 | 0.91 | 3.58 | 769 | 97.7 |
| CM | 10 | 11.0 | 2.2 | 2.48 | 1.78 | 4.25 | 6243 | 80.8 |
| CV | 22 | 19.5 | 14.0 | 8.4 | 3.61 | 12.02 | 0 | 111.1 |
| DJ | 1 | 0.0 | 0.0 | 0.46 | 0.02 | 0.47 | 0 | 111.1 |
| DZ | 48 | 5.6 | 2.7 | 3.92 | 1.18 | 5.1 | 0 | 118.1 |
| EG | 27 | 16.9 | 5.7 | 3.4 | 1.72 | 5.12 | 0 | 104.0 |
| EH | 4 | 1.4 | 1.3 | 1.73 | 0.37 | 2.1 | 0 | 68.3 |
| ER | 6 | 3.9 | 2.9 | 2.17 | 0.97 | 3.14 | 0 | 40.4 |
| ET | 15 | 23.8 | 1.2 | 3.7 | 0.48 | 4.19 | 0 | 80.1 |
| GA | 9 | 0.3 | 0.1 | 1.21 | 0.09 | 1.3 | 0 | 77.4 |
| GH | 16 | 3.3 | 0.9 | 1.73 | 1.31 | 3.04 | 3056 | 80.3 |
| GM | 8 | 1.2 | 0.3 | 1.38 | 0.14 | 1.52 | 0 | 80.3 |
| GN | 8 | 2.4 | 0.4 | 2.48 | 0.13 | 2.61 | 0 | 71.0 |
| GQ | 7 | 18.8 | 7.1 | 4.42 | 2.13 | 6.55 | 0 | 116.1 |
| GW | 9 | 0.7 | 0.2 | 1.89 | 0.1 | 1.99 | 0 | 112.8 |
| KE | 47 | 7.0 | 4.2 | 2.99 | 1.26 | 4.25 | 0 | 113.8 |
| KM | 3 | 0.7 | 0.5 | 1.86 | 0.16 | 2.02 | 0 | 60.6 |
| LR | 15 | 2.5 | 0.8 | 2.01 | 0.41 | 2.41 | 0 | 63.1 |
| LS | 1 | 0.8 | 0.8 | 0.6 | 0.11 | 0.71 | 0 | 33.6 |
| LY | 3 | 0.5 | 0.3 | 1.39 | 0.12 | 1.52 | 0 | 28.0 |
| MA | 10 | 2.1 | 1.4 | 1.26 | 0.36 | 1.62 | 0 | 37.3 |
| MG | 24 | 81.1 | 18.3 | 15.52 | 3.82 | 19.34 | 0 | 241.1 |
| ML | 20 | 0.7 | 0.5 | 3.62 | 0.56 | 4.17 | 1567 | 241.2 |
| MR | 15 | 2.0 | 0.4 | 2.15 | 0.15 | 2.3 | 0 | 204.1 |
| MU | 1 | 0.4 | 0.4 | 0.56 | 0.06 | 0.62 | 0 | 31.5 |
| MW | 3 | 63.7 | 9.2 | 7.47 | 1.93 | 9.41 | 0 | 206.8 |
| MZ | 11 | 61.3 | 6.6 | 7.34 | 1.58 | 8.92 | 0 | 208.5 |
| NA | 14 | 3.1 | 2.1 | 1.55 | 0.42 | 1.98 | 0 | 156.3 |
| NE | 8 | 1.6 | 0.2 | 1.23 | 0.47 | 1.69 | 3332 | 156.6 |
| NG | 37 | 11.4 | 1.7 | 2.81 | 2.02 | 4.83 | 12249 | 167.5 |
| RW | 1 | 3.3 | 3.3 | 0.82 | 1.98 | 2.8 | 0 | 176.9 |
| SC | 1 | 20.7 | 20.7 | 1.97 | 4.98 | 6.95 | 0 | 176.9 |
| SD | 19 | 1.2 | 0.9 | 3.18 | 0.18 | 3.36 | 0 | 137.5 |
| SL | 5 | 11.2 | 1.3 | 2.32 | 0.4 | 2.73 | 0 | 146.2 |
| SN | 14 | 23.6 | 7.1 | 3.6 | 1.3 | 4.91 | 0 | 146.5 |
| SO | 18 | 2.4 | 0.4 | 1.21 | 0.08 | 1.29 | 0 | 119.7 |
| SS | 10 | 2.9 | 1.0 | 1.41 | 0.22 | 1.63 | 0 | 119.8 |
| ST | 7 | 0.1 | 0.3 | 1.4 | 0.1 | 1.5 | 0 | 95.0 |
| SZ | 4 | 3.5 | 1.0 | 1.63 | 0.21 | 1.84 | 0 | 95.0 |
| TD | 23 | 0.1 | 0.1 | 1.77 | 0.24 | 2.01 | 1152 | 35.5 |
| TG | 5 | 1.8 | 0.1 | 1.67 | 0.16 | 1.83 | 798 | 35.5 |
| TN | 6 | 54.8 | 5.5 | 29.16 | 1.11 | 30.28 | 0 | 149.6 |
| TZ | 1 | 11.5 | 11.5 | 1.27 | 4.75 | 6.02 | 0 | 163.9 |
| UG | 4 | 37.4 | 2.6 | 6.77 | 0.51 | 7.29 | 0 | 164.0 |
| ZA | 9 | 93.5 | 20.0 | 10.22 | 3.71 | 13.93 | 0 | 300.3 |
| ZM | 10 | 123.0 | 10.5 | 17.64 | 2.15 | 19.79 | 0 | 315.1 |
| ZW | 10 | 43.0 | 7.2 | 6.23 | 1.36 | 7.59 | 0 | 325.0 |
