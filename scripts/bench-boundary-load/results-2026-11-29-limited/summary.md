# Boundary-load bench

```
bench_id=c7lim
after=f032e8caf9162dbdf38f5e84b40e5e28042a690a
before=origin/development 8a464dad72b2885898f211425e65a0611b848b90
postgis_image=postgis/postgis:15-3.4
api_memory=1g api_gomemlimit=768MiB
host=MINGW64_NT-10.0-26300 3.6.10-5a1665c8.x86_64 x86_64; docker 29.9.3; cpus 20; mem 16596701184
```

- Countries loaded: 55; failed: 0 
- Source units loaded: 689 (ADM1 units of the adm1 entries, plus one outline per adm0 entry)
- admin_boundaries rows written: 736 (the source units plus one ADM0 union per adm1 entry)
- Downloaded: 855.0 MB in archives; members parsed: 203.2 MB
- Longest load transaction: SC 4.8 s (criterion 150 s; lease TTL 300 s); sum of transactions 53.8 s
- Longest country, download to commit: ZM 19.14 s
- First run, boundary load total: 305.0 s (loaded 55, skipped 0, failed None, not reached within BOUNDARY_RUN_BUDGET None)
- Ingestion started 305.0 s after the boundary load began
- Scheduler countries at start: 2; ingested this run: ['GH', 'NG']
- Peak memory of the API process (VmHWM): 316 MiB; largest per-country RSS peak ZM 299.4 MiB
- Second start (no internet): loaded None, skipped 55, deferred None, failed None, commits 0, failures 0, 5 ms

Container memory (cgroup v2; the limit applies to memory.peak, not to VmHWM):

- before: limit 1024 MiB, cgroup peak 42 MiB, oom_kill events 0, OOMKilled false, exit code 0
- load: limit 1024 MiB, cgroup peak 314 MiB, oom_kill events 0, OOMKilled false, exit code 0
- second: limit 1024 MiB, cgroup peak 13 MiB, oom_kill events 0, OOMKilled false, exit code 0

Equivalence (task 4.3):

```
  dc7db0ea-ae53-470d-8c4a-2a1b9338402a  Cameroon | <null>  ->  Cameroon | North-West
== 10922 events unchanged, 5783 changed, 0 added since the first snapshot, 0 removed
RESULT: CHANGED
```

Spot check (task 4.4):

```
RESULT: 43 passed (ISO name or alias), 3 coverage-only exception(s) (LY MG TN), 0 failed
```

| code | units | archive MB | member MB | download+parse s | tx s | total s | re-enriched | RSS peak MiB |
|---|---|---|---|---|---|---|---|---|
| AO | 18 | 6.4 | 3.2 | 4.53 | 0.89 | 5.41 | 0 | 42.0 |
| BF | 17 | 22.9 | 10.3 | 4.01 | 2.95 | 6.96 | 1216 | 88.9 |
| BI | 1 | 0.0 | 0.0 | 1.54 | 0.01 | 1.55 | 0 | 89.2 |
| BJ | 12 | 0.2 | 0.1 | 6.5 | 0.32 | 6.82 | 1614 | 90.1 |
| BW | 1 | 1.8 | 1.8 | 1.47 | 0.19 | 1.66 | 0 | 98.3 |
| CD | 26 | 25.5 | 4.2 | 4.91 | 1.21 | 6.12 | 456 | 109.8 |
| CF | 20 | 2.4 | 0.7 | 1.79 | 0.31 | 2.1 | 504 | 97.1 |
| CG | 12 | 0.5 | 0.4 | 1.32 | 0.1 | 1.42 | 0 | 97.3 |
| CI | 33 | 13.5 | 2.5 | 3.62 | 0.79 | 4.4 | 769 | 97.3 |
| CM | 10 | 11.0 | 2.2 | 4.72 | 1.45 | 6.17 | 6243 | 71.6 |
| CV | 22 | 19.5 | 14.0 | 3.81 | 3.17 | 6.98 | 0 | 115.0 |
| DJ | 1 | 0.0 | 0.0 | 0.54 | 0.04 | 0.58 | 0 | 115.1 |
| DZ | 48 | 5.6 | 2.7 | 3.63 | 1.03 | 4.65 | 0 | 116.4 |
| EG | 27 | 16.9 | 5.7 | 3.04 | 1.24 | 4.27 | 0 | 91.5 |
| EH | 4 | 1.4 | 1.3 | 1.41 | 0.23 | 1.64 | 0 | 73.7 |
| ER | 6 | 3.9 | 2.9 | 2.7 | 0.77 | 3.47 | 0 | 36.7 |
| ET | 15 | 23.8 | 1.2 | 3.44 | 0.25 | 3.69 | 0 | 71.8 |
| GA | 9 | 0.3 | 0.1 | 1.23 | 0.05 | 1.28 | 0 | 72.1 |
| GH | 16 | 3.3 | 0.9 | 2.48 | 1.26 | 3.75 | 3056 | 72.2 |
| GM | 8 | 1.2 | 0.3 | 1.46 | 0.08 | 1.54 | 0 | 65.5 |
| GN | 8 | 2.4 | 0.4 | 1.85 | 0.11 | 1.96 | 0 | 29.7 |
| GQ | 7 | 18.8 | 7.1 | 3.42 | 1.54 | 4.95 | 0 | 82.6 |
| GW | 9 | 0.7 | 0.2 | 1.39 | 0.07 | 1.46 | 0 | 83.3 |
| KE | 47 | 7.0 | 4.2 | 1.82 | 1.03 | 2.85 | 0 | 83.4 |
| KM | 3 | 0.7 | 0.5 | 6.86 | 0.13 | 6.99 | 0 | 50.5 |
| LR | 15 | 2.5 | 0.8 | 1.85 | 0.21 | 2.06 | 0 | 30.1 |
| LS | 1 | 0.8 | 0.8 | 0.59 | 0.08 | 0.67 | 0 | 30.1 |
| LY | 3 | 0.5 | 0.3 | 1.35 | 0.09 | 1.44 | 0 | 27.3 |
| MA | 10 | 2.1 | 1.4 | 1.51 | 0.3 | 1.81 | 0 | 32.4 |
| MG | 24 | 81.1 | 18.3 | 12.12 | 3.87 | 15.99 | 0 | 227.7 |
| ML | 20 | 0.7 | 0.5 | 2.77 | 0.5 | 3.27 | 1567 | 227.9 |
| MR | 15 | 2.0 | 0.4 | 1.72 | 0.09 | 1.81 | 0 | 203.0 |
| MU | 1 | 0.4 | 0.4 | 0.59 | 0.06 | 0.65 | 0 | 31.0 |
| MW | 3 | 63.7 | 9.2 | 8.32 | 2.11 | 10.43 | 0 | 176.0 |
| MZ | 11 | 61.3 | 6.6 | 8.11 | 1.5 | 9.61 | 0 | 255.8 |
| NA | 14 | 3.1 | 2.1 | 1.87 | 0.38 | 2.25 | 0 | 256.2 |
| NE | 8 | 1.6 | 0.2 | 1.24 | 0.4 | 1.64 | 3332 | 256.4 |
| NG | 37 | 11.4 | 1.7 | 2.95 | 1.96 | 4.91 | 12249 | 259.6 |
| RW | 1 | 3.3 | 3.3 | 0.81 | 1.94 | 2.74 | 0 | 259.7 |
| SC | 1 | 20.7 | 20.7 | 2.07 | 4.8 | 6.87 | 0 | 106.7 |
| SD | 19 | 1.2 | 0.9 | 3.36 | 0.16 | 3.52 | 0 | 108.3 |
| SL | 5 | 11.2 | 1.3 | 3.42 | 0.37 | 3.79 | 0 | 123.3 |
| SN | 14 | 23.6 | 7.1 | 5.16 | 1.29 | 6.45 | 0 | 141.8 |
| SO | 18 | 2.4 | 0.4 | 1.8 | 0.09 | 1.89 | 0 | 136.3 |
| SS | 10 | 2.9 | 1.0 | 2.02 | 0.25 | 2.27 | 0 | 136.3 |
| ST | 7 | 0.1 | 0.3 | 1.35 | 0.12 | 1.46 | 0 | 136.3 |
| SZ | 4 | 3.5 | 1.0 | 1.68 | 0.22 | 1.9 | 0 | 136.3 |
| TD | 23 | 0.1 | 0.1 | 1.21 | 0.23 | 1.43 | 1152 | 102.5 |
| TG | 5 | 1.8 | 0.1 | 1.89 | 0.18 | 2.07 | 798 | 29.4 |
| TN | 6 | 54.8 | 5.5 | 11.66 | 1.05 | 12.71 | 0 | 138.3 |
| TZ | 1 | 11.5 | 11.5 | 1.31 | 4.58 | 5.88 | 0 | 149.1 |
| UG | 4 | 37.4 | 2.6 | 6.62 | 0.48 | 7.1 | 0 | 149.2 |
| ZA | 9 | 93.5 | 20.0 | 9.78 | 3.89 | 13.67 | 0 | 299.3 |
| ZM | 10 | 123.0 | 10.5 | 17.09 | 2.06 | 19.14 | 0 | 299.4 |
| ZW | 10 | 43.0 | 7.2 | 6.18 | 1.3 | 7.49 | 0 | 298.4 |
