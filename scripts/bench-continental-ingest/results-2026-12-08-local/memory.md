# API memory during the local continental-ingestion run

- Boundary-load phase (start to the first ingestion): peak VmRSS 142.9 MiB

| run | countries | duration s | EONET | GDACS | success | degraded | failure | peak VmRSS MiB |
|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| 1 | 2 | 7.8 | 4 | 0 | 2 | 0 | 0 | 143.1 |
| 2 | 2 | 6.7 | 4 | 0 | 2 | 0 | 0 | 143.7 |
| 3 | 2 | 3.9 | 4 | 0 | 2 | 0 | 0 | 57.2 |

- Peak VmRSS during ingestion runs: 143.7 MiB
- Process high-water mark (VmHWM, whole run, boundary load included): 155.7 MiB

cgroup (container) figures:

    memory.max 1073741824
    memory.peak 160342016
    memory.current 53518336
    memory.events.low 0
    memory.events.high 0
    memory.events.max 0
    memory.events.oom 0
    memory.events.oom_kill 0
    memory.events.oom_group_kill 0

    oom_killed=false exit_code=0 restart_count=0 memory_limit_bytes=1073741824
