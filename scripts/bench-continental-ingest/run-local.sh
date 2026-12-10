#!/usr/bin/env bash
# Local continental-ingestion measurement (feature-continental-coverage task
# 5.11, local half; the 24-hour staging run is `report.py` against staging
# after promotion).
#
# Runs the real API image (api/Dockerfile, built from this checkout) against a
# throwaway PostGIS with the staging container settings that matter (1 GiB
# hard memory limit with no swap, GOMEMLIMIT=768MiB, read-only root, tmpfs
# /tmp), real HDX boundaries and real EONET and GDACS:
#
#   1. The API starts with INGEST_INTERVAL_MIN=1 and the boundary loader on.
#      The startup run loads every manifest entry (about 855 MB from HDX and
#      geoBoundaries), then ingests every enabled country with loaded
#      boundaries; later runs skip the unchanged boundaries and only ingest.
#   2. Its JSON log and a memory sample every 0.25 s (VmRSS and VmHWM of the
#      API process) are recorded until RUNS ingestion runs have finished.
#   3. /health and /ready are saved with their status codes and sizes, and
#      the cgroup memory figures (memory.peak, memory.events) are read.
#   4. report.py reads ingestion_runs from the database (read only) and writes
#      summary.md, per-run.csv and per-country.csv; memory.py writes memory.md.
#   5. health-query-year.sql times the /health per-country query against a
#      year of runs at 46 countries (synthetic rows, rolled back).
#
#   scripts/bench-continental-ingest/run-local.sh OUT_DIR
#
# Environment:
#   RUNS            ingestion runs to record (default 3). With a one-minute
#                   interval runs follow each other; keep it small, EONET and
#                   GDACS are public services
#   BENCH_ID        suffix for container, network and image names (default random)
#   BENCH_DB_PORT   host port for the database, 127.0.0.1 only (default 55441)
#   BENCH_API_PORT  host port for the API, 127.0.0.1 only (default 18089)
#   POSTGIS_IMAGE   default postgis/postgis:15-3.4 (mirror.gcr.io/... when
#                   Docker Hub is unreachable)
#   API_MEMORY      hard memory limit, swap equal to it (default 1g)
#   API_GOMEMLIMIT  default 768MiB
#   TIMEOUT_S       how long to wait for the runs (default 5400)
#   KEEP=1          keep the containers, network and image afterwards
#
# FOR A LOCAL MACHINE ONLY: it starts its own database and touches no other.
# Requires: bash, docker, git, curl, python3 (run as `python -I`).

set -euo pipefail
export MSYS_NO_PATHCONV=1 # Git Bash on Windows: do not rewrite /paths in docker args

OUT="${1:?usage: $0 OUT_DIR}"
ID="${BENCH_ID:-$(date +%s)$RANDOM}"
DB_PORT="${BENCH_DB_PORT:-55441}"
API_PORT="${BENCH_API_PORT:-18089}"
POSTGIS_IMAGE="${POSTGIS_IMAGE:-postgis/postgis:15-3.4}"
RUNS="${RUNS:-3}"
TIMEOUT="${TIMEOUT_S:-5400}"
API_MEMORY="${API_MEMORY:-1g}"
API_GOMEMLIMIT="${API_GOMEMLIMIT:-768MiB}"
PY="${PYTHON:-python}"
CURL=(curl -sS --max-time 30)
# Windows curl (Schannel) cannot check revocation for some hosts.
case "$(uname -s)" in MINGW* | MSYS* | CYGWIN*) CURL+=(--ssl-no-revoke) ;; esac

abs() { (cd "$1" && (pwd -W 2>/dev/null || pwd)); }
HERE="$(abs "$(dirname "$0")")"
REPO="$(abs "$HERE/../..")"
DB="vigil-ingest-bench-db-$ID"
API="vigil-ingest-bench-api-$ID"
NET="vigil-ingest-bench-net-$ID"
IMG="vigil-ingest-bench-api:$ID"
DB_USER=vigil
DB_PASS=bench-only
DB_NAME=vigil
DSN="postgres://$DB_USER:$DB_PASS@db:5432/$DB_NAME?sslmode=disable"

mkdir -p "$OUT"
if [ -n "$(ls -A "$OUT")" ]; then
  echo "OUT_DIR $OUT must be empty" >&2
  exit 2
fi
OUT="$(abs "$OUT")"
host_path() { if command -v cygpath >/dev/null 2>&1; then cygpath -w "$1"; else printf '%s' "$1"; fi; }
log() { printf '%s %s\n' "$(date -u +%H:%M:%S)" "$*" | tee -a "$OUT/run.log" >&2; }

cleanup() {
  if [ "${KEEP:-0}" = 1 ]; then
    log "KEEP=1: leaving $API, $DB, $NET, $IMG"
    return
  fi
  docker rm -f -v "$API" "$DB" >/dev/null 2>&1 || true
  docker network rm "$NET" >/dev/null 2>&1 || true
  docker rmi "$IMG" >/dev/null 2>&1 || true
}
trap cleanup EXIT

{
  echo "bench_id=$ID"
  echo "commit=$(git -C "$REPO" rev-parse HEAD)$(git -C "$REPO" diff --quiet HEAD -- api || echo '+dirty')"
  echo "postgis_image=$POSTGIS_IMAGE runs=$RUNS"
  echo "api_memory=$API_MEMORY api_gomemlimit=$API_GOMEMLIMIT interval_min=1 country_pause_ms=1000"
  echo "host=$(uname -srm); docker $(docker version --format '{{.Server.Version}}'); cpus $(docker info --format '{{.NCPU}}'); mem $(docker info --format '{{.MemTotal}}')"
} >"$OUT/versions.txt"

log "bench $ID: building $IMG"
docker build -q -t "$IMG" "$(host_path "$REPO/api")" >/dev/null

docker network create "$NET" >/dev/null
docker run -d --name "$DB" --network "$NET" --network-alias db -p "127.0.0.1:$DB_PORT:5432" \
  -e POSTGRES_USER="$DB_USER" -e POSTGRES_PASSWORD="$DB_PASS" -e POSTGRES_DB="$DB_NAME" \
  "$POSTGIS_IMAGE" >/dev/null
for _ in $(seq 1 60); do
  docker exec "$DB" pg_isready -U "$DB_USER" -d "$DB_NAME" >/dev/null 2>&1 && break
  sleep 1
done
sleep 3 # the image restarts postgres once after init

T0="$(date -u +%Y-%m-%dT%H:%M:%SZ)"
log "starting the API (window from $T0)"
docker run -d --name "$API" --network "$NET" -p "127.0.0.1:$API_PORT:8080" \
  --read-only --tmpfs /tmp --cap-drop ALL --security-opt no-new-privileges:true \
  --memory "$API_MEMORY" --memory-swap "$API_MEMORY" -e "GOMEMLIMIT=$API_GOMEMLIMIT" \
  -v "$(host_path "$OUT"):/bench" \
  -e DATABASE_URL="$DSN" -e APP_ENV=bench -e LOG_LEVEL=info \
  -e INGEST_INTERVAL_MIN=1 -e INGEST_COUNTRY_PAUSE_MS=1000 -e BOUNDARY_LOADER_ENABLED=true \
  "$IMG" >/dev/null
sleep 1
# VmRSS and VmHWM (kB) of the API (PID 1) every 0.25 s, with the container's
# epoch seconds (busybox date has whole seconds only).
docker exec -d "$API" sh -c 'while :; do
    printf "%s %s %s\n" "$(date -u +%s)" "$(awk "/^VmRSS/{print \$2}" /proc/1/status)" "$(awk "/^VmHWM/{print \$2}" /proc/1/status)" >> /bench/mem.txt
    usleep 250000
  done'

waited=0
while :; do
  n=$(docker logs "$API" 2>/dev/null | grep -c '"msg":"scheduler: ingestion complete"' || true)
  [ "$n" -ge "$RUNS" ] && break
  if ! docker ps -q --filter "name=^${API}$" | grep -q .; then
    log "the API container exited"
    break
  fi
  if [ "$waited" -ge "$TIMEOUT" ]; then
    log "timed out after ${TIMEOUT}s with $n run(s) finished"
    break
  fi
  sleep 5
  waited=$((waited + 5))
done
T1="$(date -u +%Y-%m-%dT%H:%M:%SZ)"
log "recorded $n run(s); window ends $T1"

# /health and /ready while the API is up: status code, size and body.
for p in health ready; do
  res=$("${CURL[@]}" -o "$OUT/$p.json" -w '%{http_code} %{time_total}' "http://127.0.0.1:$API_PORT/$p" || echo "fail n/a")
  printf '%s status=%s seconds=%s bytes=%s\n' "$p" "${res% *}" "${res#* }" "$(wc -c <"$OUT/$p.json" | tr -d ' ')" >>"$OUT/endpoints.txt"
done
cat "$OUT/endpoints.txt" | tee -a "$OUT/run.log"

docker exec "$API" sh -c 'for f in memory.max memory.peak memory.current; do printf "%s %s\n" "$f" "$(cat /sys/fs/cgroup/$f 2>/dev/null || echo n/a)"; done
    sed "s/^/memory.events./" /sys/fs/cgroup/memory.events 2>/dev/null' >"$OUT/cgroup.txt" 2>/dev/null || echo "exec_failed 1" >>"$OUT/cgroup.txt"
docker stop -t 20 "$API" >/dev/null 2>&1 || true
docker logs "$API" >"$OUT/api.log" 2>&1 || true
docker inspect -f 'oom_killed={{.State.OOMKilled}} exit_code={{.State.ExitCode}} restart_count={{.RestartCount}} memory_limit_bytes={{.HostConfig.Memory}}' "$API" >"$OUT/container-state.txt" 2>/dev/null || echo "inspect_failed=1" >"$OUT/container-state.txt"

# Upstream behaviour seen in the log: EONET 429/503 retries, transient errors,
# GDACS answers that degraded a country, boundary loads.
{
  printf 'eonet_rate_limited_retries %s\n' "$(grep -c '"msg":"ingestion: high demand, retrying"' "$OUT/api.log" || true)"
  printf 'eonet_transient_retries %s\n' "$(grep -c '"msg":"ingestion: transient error, retrying"' "$OUT/api.log" || true)"
  printf 'country_runs_with_gdacs_upstream_failures %s\n' "$(grep '"msg":"ingestion: run complete"' "$OUT/api.log" | grep -vc '"events_geom_upstream_failed":0' || true)"
  printf 'boundary_loaded %s\n' "$(grep -c '"msg":"boundary load committed"' "$OUT/api.log" || true)"
  printf 'boundary_failed %s\n' "$(grep -c '"msg":"boundary load failed"' "$OUT/api.log" || true)"
} >"$OUT/upstream.txt"
cat "$OUT/upstream.txt" | tee -a "$OUT/run.log"

# Before the reports, while the database is certainly up.
log "health query at a year of runs (synthetic rows, rolled back)"
# psql pads its table cells and ends with a blank line; strip the trailing
# blanks and the blank lines at the end so the result commits cleanly
# (git diff --check).
docker exec -i "$DB" psql -X -q -v ON_ERROR_STOP=1 -U "$DB_USER" -d "$DB_NAME" <"$HERE/health-query-year.sql" 2>&1 \
  | sed 's/[[:space:]]*$//' | awk 'NF { while (blank > 0) { print ""; blank-- } print; next } { blank++ }' \
  >"$OUT/health-query-year.txt" || log "health-query-year.sql failed"

log "report: ingestion_runs in [$T0, $T1)"
"$PY" -I "$HERE/report.py" --psql "docker exec -i $DB psql -U $DB_USER -d $DB_NAME" \
  --since "$T0" --until "$T1" --out "$OUT" >/dev/null || log "report.py failed"
"$PY" -I "$HERE/memory.py" "$OUT" >/dev/null || log "memory.py failed"

# From inside OUT: on Windows OUT is C:/..., and GNU tar reads "C:" in an
# archive name as a remote host.
(cd "$OUT" && tar -czf raw.tar.gz api.log mem.txt runs.csv health.json ready.json)
rm -f "$OUT/api.log" "$OUT/mem.txt"
log "done: $OUT/summary.md, $OUT/memory.md"
