# Boundary-load bench

```
bench_id=hdx1210r
after=bb6bde5d0246cda143a39b61ef0807e8ea326432
before=8a464da 8a464dad72b2885898f211425e65a0611b848b90
postgis_image=postgis/postgis:15-3.4
api_memory=1g api_gomemlimit=768MiB
hdx_downloads=local mirror of a survey cache (hdx-mirror.py)
host=MINGW64_NT-10.0-26300 3.6.12-d25c02bd.x86_64 x86_64; docker 29.10.1; cpus 20; mem 16596697088
```

- Countries loaded: 55; failed: 0
- Source units loaded: 789 (ADM1 units of the adm1 entries, plus one outline per adm0 entry)
- admin_boundaries rows written: 844 (the source units plus one ADM0 union per adm1 entry)
- Downloaded: 1191.4 MB in archives; members parsed: 206.0 MB
- Longest load transaction: CD 8.81 s (criterion 150 s; lease TTL 300 s); sum of transactions 73.3 s
- Longest country, download to commit: CD 20.74 s
- First run, boundary load total: 173.5 s (loaded 55, skipped 0, failed None, not reached within BOUNDARY_RUN_BUDGET None)
- Ingestion started 173.5 s after the boundary load began
- Scheduler countries at start: None; ingested this run: ['CG', 'CI', 'CM']
- Peak memory of the API process (VmHWM): 235 MiB; largest per-country RSS peak EG 233.9 MiB
- Second start (no internet): loaded None, skipped 55, deferred None, failed None, commits 0, failures 0, 6 ms

Container memory (cgroup v2; the limit applies to memory.peak, not to VmHWM):

- before: limit 1024 MiB, cgroup peak 21 MiB, oom_kill events 0, OOMKilled false, exit code 0
- load: limit 1024 MiB, cgroup peak 430 MiB, oom_kill events 0, OOMKilled false, exit code 0
- second: limit 1024 MiB, cgroup peak 13 MiB, oom_kill events 0, OOMKilled false, exit code 0

- Peak BOUNDARY_TMP_DIR size (du, sampled every 0.25 s): 318.1 MiB; largest archive CD 333.5 MB
- Files left in BOUNDARY_TMP_DIR after the load: 0; after the second start: 0

Cross-country ADM1 overlaps over 100 km2 (disputed areas):

```
a_cc	a_name	a_km2	b_cc	b_name	b_km2	overlap_km2	exact_tie	probe_winner
EG	Hala'ib Triangle	17706.9	SD	Hala'ib Triangle	17706.9	17706.9	t	EG:Hala'ib Triangle
SD	Abyei	10489.0	SS	Abyei	10489.0	10489.0	t	SD:Abyei
KE	Ilemi Triangle	3176.5	SS	Ilemi Triangle	3176.5	3176.5	t	KE:Ilemi Triangle
(3 rows)
```

Equivalence (task 4.3):

```
  991d5dde-c17f-4d23-9cca-987b8e7806b4  Benin | <null>  ->  Benin | Borgou
== 10887 events unchanged, 5829 changed, 22 added since the first snapshot, 0 removed
RESULT: CHANGED
```

Spot check (task 4.4):

```
RESULT: 53 passed (ISO name or alias), 3 coverage-only exception(s) (LY MG TN), 0 failed
```

| code | units | archive MB | member MB | download+parse s | tx s | total s | re-enriched | RSS peak MiB |
|---|---|---|---|---|---|---|---|---|
| AO | 21 | 35.1 | 16.7 | 1.85 | 5.1 | 6.95 | 0 | 130.4 |
| BF | 17 | 17.9 | 6.6 | 0.68 | 3.35 | 4.03 | 1219 | 143.3 |
| BI | 5 | 149.9 | 12.7 | 4.08 | 3.92 | 8.0 | 0 | 149.5 |
| BJ | 12 | 0.7 | 0.4 | 0.07 | 0.39 | 0.47 | 1613 | 106.3 |
| BW | 17 | 0.9 | 0.4 | 0.1 | 0.13 | 0.22 | 0 | 109.3 |
| CD | 26 | 333.5 | 29.9 | 11.94 | 8.81 | 20.74 | 486 | 222.1 |
| CF | 20 | 1.1 | 0.7 | 0.13 | 0.36 | 0.49 | 504 | 222.4 |
| CG | 12 | 1.8 | 0.9 | 0.12 | 0.32 | 0.43 | 0 | 222.6 |
| CI | 33 | 6.0 | 2.5 | 0.32 | 0.98 | 1.3 | 770 | 222.7 |
| CM | 10 | 4.9 | 1.7 | 0.31 | 1.39 | 1.7 | 6247 | 222.7 |
| CV | 22 | 1.6 | 1.6 | 0.15 | 0.47 | 0.62 | 0 | 222.8 |
| DJ | 6 | 0.3 | 0.2 | 0.06 | 0.06 | 0.12 | 0 | 222.8 |
| DZ | 58 | 5.3 | 2.5 | 0.31 | 1.2 | 1.51 | 0 | 227.9 |
| EG | 28 | 112.5 | 6.2 | 3.32 | 1.81 | 5.13 | 0 | 233.9 |
| EH | 4 | 0.1 | 0.1 | 0.05 | 0.04 | 0.08 | 0 | 59.4 |
| ER | 6 | 3.3 | 2.3 | 0.32 | 0.89 | 1.22 | 0 | 35.7 |
| ET | 15 | 21.1 | 1.3 | 0.59 | 0.36 | 0.95 | 0 | 36.1 |
| GA | 9 | 0.9 | 0.6 | 0.11 | 0.21 | 0.32 | 0 | 30.2 |
| GH | 16 | 14.3 | 6.7 | 0.54 | 3.16 | 3.7 | 3064 | 70.6 |
| GM | 8 | 0.6 | 0.3 | 0.08 | 0.09 | 0.17 | 0 | 70.7 |
| GN | 8 | 1.3 | 0.6 | 0.09 | 0.25 | 0.34 | 0 | 71.0 |
| GQ | 7 | 8.0 | 5.6 | 0.65 | 1.72 | 2.37 | 0 | 71.1 |
| GW | 9 | 0.5 | 0.3 | 0.08 | 0.11 | 0.19 | 0 | 55.1 |
| KE | 48 | 6.1 | 3.9 | 0.4 | 1.14 | 1.54 | 0 | 59.3 |
| KM | 3 | 0.6 | 0.4 | 0.07 | 0.2 | 0.27 | 0 | 55.5 |
| LR | 15 | 1.3 | 0.8 | 0.11 | 0.3 | 0.41 | 0 | 56.6 |
| LS | 10 | 2.8 | 1.7 | 0.2 | 0.5 | 0.7 | 0 | 56.6 |
| LY | 3 | 0.6 | 0.4 | 0.09 | 0.09 | 0.18 | 0 | 34.7 |
| MA | 10 | 6.6 | 3.6 | 0.4 | 1.22 | 1.62 | 0 | 46.2 |
| MG | 24 | 56.4 | 10.8 | 1.59 | 3.45 | 5.04 | 0 | 107.9 |
| ML | 20 | 1.1 | 0.7 | 0.11 | 0.79 | 0.9 | 1566 | 108.8 |
| MR | 15 | 1.1 | 0.5 | 0.09 | 0.14 | 0.23 | 0 | 109.4 |
| MU | 12 | 2.1 | 2.8 | 0.25 | 0.86 | 1.12 | 0 | 109.6 |
| MW | 3 | 20.7 | 1.2 | 0.77 | 0.35 | 1.12 | 0 | 105.6 |
| MZ | 11 | 57.1 | 8.2 | 1.25 | 2.28 | 3.54 | 0 | 105.6 |
| NA | 14 | 3.6 | 2.1 | 0.26 | 0.64 | 0.9 | 0 | 76.8 |
| NE | 8 | 1.0 | 0.4 | 0.1 | 0.63 | 0.74 | 3330 | 78.0 |
| NG | 37 | 6.1 | 1.8 | 0.27 | 2.75 | 3.03 | 12253 | 78.1 |
| RW | 5 | 12.0 | 1.4 | 0.48 | 0.42 | 0.91 | 0 | 33.8 |
| SC | 4 | 24.9 | 18.7 | 1.28 | 6.81 | 8.09 | 0 | 136.4 |
| SD | 20 | 1.4 | 1.0 | 0.13 | 0.3 | 0.43 | 0 | 137.2 |
| SL | 5 | 5.3 | 1.1 | 0.33 | 0.48 | 0.81 | 0 | 137.4 |
| SN | 14 | 8.5 | 3.7 | 0.32 | 1.0 | 1.31 | 0 | 151.2 |
| SO | 18 | 0.4 | 0.3 | 0.14 | 0.28 | 0.42 | 0 | 154.0 |
| SS | 12 | 1.9 | 0.5 | 0.14 | 0.17 | 0.3 | 0 | 154.4 |
| ST | 7 | 0.1 | 0.1 | 0.06 | 0.09 | 0.15 | 0 | 154.5 |
| SZ | 4 | 2.0 | 1.0 | 0.13 | 0.33 | 0.46 | 0 | 159.7 |
| TD | 23 | 0.5 | 0.4 | 0.1 | 0.39 | 0.48 | 1151 | 159.7 |
| TG | 5 | 0.7 | 0.2 | 0.11 | 0.38 | 0.49 | 783 | 159.7 |
| TN | 6 | 27.1 | 4.6 | 0.8 | 1.64 | 2.44 | 0 | 49.4 |
| TZ | 31 | 27.9 | 6.7 | 1.47 | 2.34 | 3.81 | 0 | 76.1 |
| UG | 4 | 31.1 | 1.6 | 1.08 | 0.47 | 1.55 | 0 | 76.3 |
| ZA | 9 | 73.4 | 12.5 | 3.06 | 3.92 | 6.99 | 0 | 118.3 |
| ZM | 10 | 51.3 | 7.8 | 1.79 | 2.48 | 4.27 | 0 | 118.3 |
| ZW | 10 | 34.1 | 4.6 | 1.38 | 1.32 | 2.7 | 0 | 89.2 |
