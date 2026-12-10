# Boundary-load bench

```
bench_id=hdx1210m
after=fe2b17efb5ec2eb923f89e9d298f144294079d2e+dirty
before=8a464da 8a464dad72b2885898f211425e65a0611b848b90
postgis_image=postgis/postgis:15-3.4
api_memory=1g api_gomemlimit=768MiB
hdx_downloads=local mirror of a survey cache (hdx-mirror.py)
host=MINGW64_NT-10.0-26300 3.6.12-d25c02bd.x86_64 x86_64; docker 29.10.1; cpus 20; mem 16596701184
```

- Countries loaded: 55; failed: 0
- Source units loaded: 789 (ADM1 units of the adm1 entries, plus one outline per adm0 entry)
- admin_boundaries rows written: 844 (the source units plus one ADM0 union per adm1 entry)
- Downloaded: 1191.4 MB in archives; members parsed: 206.0 MB
- Longest load transaction: CD 9.26 s (criterion 150 s; lease TTL 300 s); sum of transactions 76.2 s
- Longest country, download to commit: CD 21.78 s
- First run, boundary load total: 180.5 s (loaded 55, skipped 0, failed None, not reached within BOUNDARY_RUN_BUDGET None)
- Ingestion started 180.5 s after the boundary load began
- Scheduler countries at start: None; ingested this run: ['CG', 'CI', 'CM']
- Peak memory of the API process (VmHWM): 224 MiB; largest per-country RSS peak CD 224.0 MiB
- Second start (no internet): loaded None, skipped 55, deferred None, failed None, commits 0, failures 0, 5 ms

Container memory (cgroup v2; the limit applies to memory.peak, not to VmHWM):

- before: limit 1024 MiB, cgroup peak 22 MiB, oom_kill events 0, OOMKilled false, exit code 0
- load: limit 1024 MiB, cgroup peak 448 MiB, oom_kill events 0, OOMKilled false, exit code 0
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
  0742b4ed-dc91-433c-b2ed-061405663101  Chad | <null>  ->  Chad | Mayo Kebbi Ouest
== 10887 events unchanged, 5829 changed, 22 added since the first snapshot, 0 removed
RESULT: CHANGED
```

Spot check (task 4.4):

```
RESULT: 51 passed (ISO name or alias), 3 coverage-only exception(s) (LY MG TN), 0 failed
```

| code | units | archive MB | member MB | download+parse s | tx s | total s | re-enriched | RSS peak MiB |
|---|---|---|---|---|---|---|---|---|
| AO | 21 | 35.1 | 16.7 | 2.02 | 5.8 | 7.82 | 0 | 145.8 |
| BF | 17 | 17.9 | 6.6 | 1.07 | 3.43 | 4.5 | 1219 | 145.8 |
| BI | 5 | 149.9 | 12.7 | 6.4 | 4.39 | 10.79 | 0 | 98.5 |
| BJ | 12 | 0.7 | 0.4 | 0.1 | 0.4 | 0.49 | 1613 | 99.7 |
| BW | 17 | 0.9 | 0.4 | 0.12 | 0.12 | 0.24 | 0 | 100.3 |
| CD | 26 | 333.5 | 29.9 | 12.52 | 9.26 | 21.78 | 486 | 224.0 |
| CF | 20 | 1.1 | 0.7 | 0.1 | 0.38 | 0.49 | 504 | 224.0 |
| CG | 12 | 1.8 | 0.9 | 0.15 | 0.36 | 0.51 | 0 | 26.4 |
| CI | 33 | 6.0 | 2.5 | 0.36 | 0.97 | 1.34 | 770 | 40.4 |
| CM | 10 | 4.9 | 1.7 | 0.3 | 1.47 | 1.77 | 6247 | 41.8 |
| CV | 22 | 1.6 | 1.6 | 0.17 | 0.5 | 0.67 | 0 | 38.9 |
| DJ | 6 | 0.3 | 0.2 | 0.05 | 0.09 | 0.14 | 0 | 35.0 |
| DZ | 58 | 5.3 | 2.5 | 0.3 | 1.32 | 1.63 | 0 | 40.8 |
| EG | 28 | 112.5 | 6.2 | 4.15 | 1.77 | 5.93 | 0 | 66.3 |
| EH | 4 | 0.1 | 0.1 | 0.05 | 0.04 | 0.1 | 0 | 66.6 |
| ER | 6 | 3.3 | 2.3 | 0.21 | 0.99 | 1.2 | 0 | 69.1 |
| ET | 15 | 21.1 | 1.3 | 0.4 | 0.45 | 0.85 | 0 | 69.1 |
| GA | 9 | 0.9 | 0.6 | 0.12 | 0.24 | 0.36 | 0 | 31.7 |
| GH | 16 | 14.3 | 6.7 | 0.64 | 3.25 | 3.9 | 3064 | 67.1 |
| GM | 8 | 0.6 | 0.3 | 0.07 | 0.1 | 0.17 | 0 | 67.5 |
| GN | 8 | 1.3 | 0.6 | 0.12 | 0.29 | 0.4 | 0 | 67.9 |
| GQ | 7 | 8.0 | 5.6 | 0.63 | 1.6 | 2.23 | 0 | 73.4 |
| GW | 9 | 0.5 | 0.3 | 0.07 | 0.15 | 0.21 | 0 | 59.9 |
| KE | 48 | 6.1 | 3.9 | 0.36 | 1.34 | 1.71 | 0 | 60.1 |
| KM | 3 | 0.6 | 0.4 | 0.08 | 0.14 | 0.22 | 0 | 54.4 |
| LR | 15 | 1.3 | 0.8 | 0.11 | 0.3 | 0.41 | 0 | 54.7 |
| LS | 10 | 2.8 | 1.7 | 0.27 | 0.58 | 0.85 | 0 | 54.7 |
| LY | 3 | 0.6 | 0.4 | 0.07 | 0.1 | 0.17 | 0 | 36.0 |
| MA | 10 | 6.6 | 3.6 | 0.42 | 1.13 | 1.55 | 0 | 49.8 |
| MG | 24 | 56.4 | 10.8 | 1.42 | 3.51 | 4.93 | 0 | 85.2 |
| ML | 20 | 1.1 | 0.7 | 0.13 | 0.95 | 1.08 | 1566 | 85.2 |
| MR | 15 | 1.1 | 0.5 | 0.11 | 0.13 | 0.24 | 0 | 60.4 |
| MU | 12 | 2.1 | 2.8 | 0.22 | 0.93 | 1.16 | 0 | 39.0 |
| MW | 3 | 20.7 | 1.2 | 0.6 | 0.43 | 1.03 | 0 | 39.0 |
| MZ | 11 | 57.1 | 8.2 | 1.86 | 2.52 | 4.38 | 0 | 81.8 |
| NA | 14 | 3.6 | 2.1 | 0.25 | 0.57 | 0.82 | 0 | 82.3 |
| NE | 8 | 1.0 | 0.4 | 0.1 | 0.67 | 0.77 | 3330 | 82.7 |
| NG | 37 | 6.1 | 1.8 | 0.33 | 2.83 | 3.16 | 12253 | 91.1 |
| RW | 5 | 12.0 | 1.4 | 0.52 | 0.33 | 0.85 | 0 | 91.2 |
| SC | 4 | 24.9 | 18.7 | 1.41 | 7.0 | 8.41 | 0 | 149.3 |
| SD | 20 | 1.4 | 1.0 | 0.17 | 0.33 | 0.5 | 0 | 150.2 |
| SL | 5 | 5.3 | 1.1 | 0.3 | 0.54 | 0.84 | 0 | 150.4 |
| SN | 14 | 8.5 | 3.7 | 0.5 | 0.88 | 1.38 | 0 | 153.5 |
| SO | 18 | 0.4 | 0.3 | 0.09 | 0.11 | 0.21 | 0 | 137.3 |
| SS | 12 | 1.9 | 0.5 | 0.14 | 0.17 | 0.31 | 0 | 26.6 |
| ST | 7 | 0.1 | 0.1 | 0.06 | 0.08 | 0.14 | 0 | 26.3 |
| SZ | 4 | 2.0 | 1.0 | 0.18 | 0.31 | 0.49 | 0 | 28.8 |
| TD | 23 | 0.5 | 0.4 | 0.08 | 0.45 | 0.53 | 1151 | 30.5 |
| TG | 5 | 0.7 | 0.2 | 0.08 | 0.3 | 0.38 | 783 | 26.4 |
| TN | 6 | 27.1 | 4.6 | 1.2 | 1.29 | 2.49 | 0 | 53.2 |
| TZ | 31 | 27.9 | 6.7 | 0.97 | 2.38 | 3.36 | 0 | 68.3 |
| UG | 4 | 31.1 | 1.6 | 1.22 | 0.46 | 1.68 | 0 | 68.4 |
| ZA | 9 | 73.4 | 12.5 | 2.16 | 4.15 | 6.31 | 0 | 115.1 |
| ZM | 10 | 51.3 | 7.8 | 1.85 | 2.58 | 4.43 | 0 | 115.3 |
| ZW | 10 | 34.1 | 4.6 | 1.32 | 1.29 | 2.61 | 0 | 86.5 |
