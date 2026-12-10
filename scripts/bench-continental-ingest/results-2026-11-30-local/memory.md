# API memory during the local continental-ingestion run

- Boundary-load phase (start to the first ingestion): peak VmRSS 275.0 MiB

| run | countries | duration s | EONET | GDACS | success | degraded | failure | peak VmRSS MiB |
|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| 1 | 43 | 1499.4 | 130 | 0 | 1 | 0 | 42 | 276.0 |
| 2 | 44 | 681.4 | 88 | 14 | 44 | 0 | 0 | 146.8 |
| 3 | 44 | 100.6 | 88 | 14 | 44 | 0 | 0 | 29.7 |
| 4 | 4 | 5.5 | 8 | 0 | 3 | 0 | 1 | 26.7 |

- Peak VmRSS during ingestion runs: 276.0 MiB
- Process high-water mark (VmHWM, whole run, boundary load included): 279.8 MiB

cgroup (container) figures:

    memory.max 1073741824
    memory.peak 288006144
    memory.current 24023040
    memory.events.low 0
    memory.events.high 0
    memory.events.max 0
    memory.events.oom 0
    memory.events.oom_kill 0
    memory.events.oom_group_kill 0

    oom_killed=false exit_code=0 restart_count=0 memory_limit_bytes=1073741824
