#!/usr/bin/env bash
# Boundary-load bench (feature-continental-coverage tasks 4.2 and 4.3, local
# half; the staging half runs after merge).
#
# Runs the real API image (api/Dockerfile) against a throwaway PostGIS and
# records what a first boundary load of the whole manifest costs:
#
#   before  The API built from $BEFORE_REF (default origin/development, whose
#           manifest holds NG and GH only) starts on a fresh database, loads
#           its manifest and ingests real NG/GH events from EONET: the state
#           staging is in before this change deploys.
#   probes  scripts/boundaries/equivalence-probes.sql adds its 16,625 probe
#           events; equivalence snapshot "before".
#   load    The API built from this checkout starts with the full manifest.
#           Its JSON log and a memory sample of the API process every 0.25 s
#           (VmRSS and VmHWM from /proc/1/status) are recorded until the
#           startup ingestion has finished.
#   after   Equivalence snapshot "after" and compare (task 4.3).
#   second  The same image starts again on a Docker network with no route to
#           the internet: an unchanged manifest must skip every country, and
#           any download attempt would fail and be logged as a failure.
#   spot    scripts/boundaries/spot-check.sh against the loaded database.
#
# Then report.py writes per-country.csv and summary.md into OUT_DIR.
#
#   scripts/bench-boundary-load/run.sh OUT_DIR
#
# OUT_DIR must not exist or be empty, and should be outside the repository
# (it holds logs, snapshots and nothing downloaded). Environment:
#   BENCH_ID        suffix for container, network and image names (default: random)
#   BENCH_DB_PORT   host port for the database, bound to 127.0.0.1 (default 55439)
#   POSTGIS_IMAGE   default postgis/postgis:15-3.4 (mirror.gcr.io/postgis/postgis:15-3.4
#                   when Docker Hub is unreachable)
#   BEFORE_REF      git ref for the "before" image (default origin/development)
#   LOAD_TIMEOUT_S  how long to wait for each phase (default 3600)
#   API_MEMORY      the API container's hard memory limit, with swap equal to it
#                   (no swap), as docker-compose.{staging,prod}.yml set it
#                   (default 1g; `none` for no limit, the unlimited arm)
#   API_GOMEMLIMIT  GOMEMLIMIT passed to the API (default 768MiB, as in the
#                   compose files; `none` to leave it unset)
#   EXPECT_EQUIVALENT=1  fail the run when any event's label changed (an NG/GH-only
#                   load, task 3.7); by default changes are recorded and explained
#                   (task 4.3) and only an equivalence error fails the run
#
# Exits 1 when the equivalence comparison errors (or, with EXPECT_EQUIVALENT=1,
# finds a change), the spot check fails, a country fails to load, the API is
# OOM-killed in any phase, or the second start does anything but skip.
# raw.tar.gz holds the evidence the reports are built from; `report.py OUT_DIR`
# regenerates them.
#   KEEP=1          keep the containers, networks and images afterwards
#
# FOR A LOCAL MACHINE ONLY: the probes are fake events. Never point it at
# staging or production; it starts its own database and touches no other.
#
# Requires: bash, docker, git, python3 (run as `python -I`).

set -euo pipefail
export MSYS_NO_PATHCONV=1 # Git Bash on Windows: do not rewrite /paths in docker args

OUT="${1:?usage: $0 OUT_DIR}"
ID="${BENCH_ID:-$(date +%s)$RANDOM}"
PORT="${BENCH_DB_PORT:-55439}"
POSTGIS_IMAGE="${POSTGIS_IMAGE:-postgis/postgis:15-3.4}"
BEFORE_REF="${BEFORE_REF:-origin/development}"
TIMEOUT="${LOAD_TIMEOUT_S:-3600}"
API_MEMORY="${API_MEMORY:-1g}"
API_GOMEMLIMIT="${API_GOMEMLIMIT:-768MiB}"
MEM_ARGS=()
[ "$API_MEMORY" = none ] || MEM_ARGS+=(--memory "$API_MEMORY" --memory-swap "$API_MEMORY")
[ "$API_GOMEMLIMIT" = none ] || MEM_ARGS+=(-e "GOMEMLIMIT=$API_GOMEMLIMIT")
PY="${PYTHON:-python}"

# `pwd -W` (Git Bash) gives C:/... paths, which native Windows git and docker
# understand; elsewhere it fails and plain pwd is used.
abs() { (cd "$1" && (pwd -W 2>/dev/null || pwd)); }
HERE="$(abs "$(dirname "$0")")"
REPO="$(abs "$HERE/../..")"
DB="vigil-bench-db-$ID"
API="vigil-bench-api-$ID"
NET="vigil-bench-net-$ID"
NET_INTERNAL="vigil-bench-int-$ID"
IMG_BEFORE="vigil-bench-api:before-$ID"
IMG_AFTER="vigil-bench-api:after-$ID"
DB_USER=vigil
DB_PASS=bench-only
DB_NAME=vigil
DSN="postgres://$DB_USER:$DB_PASS@db:5432/$DB_NAME?sslmode=disable"

FAILURES=""
mkdir -p "$OUT"
if [ -n "$(ls -A "$OUT")" ]; then
  echo "OUT_DIR $OUT must be empty" >&2
  exit 2
fi
OUT="$(abs "$OUT")"
# Docker on Windows needs a Windows path for a bind mount.
host_path() { if command -v cygpath >/dev/null 2>&1; then cygpath -w "$1"; else printf '%s' "$1"; fi; }

log() { printf '%s %s\n' "$(date -u +%H:%M:%S)" "$*" | tee -a "$OUT/run.log" >&2; }

cleanup() {
  if [ "${KEEP:-0}" = 1 ]; then
    log "KEEP=1: leaving $DB, $NET, $NET_INTERNAL, $IMG_BEFORE, $IMG_AFTER"
    return
  fi
  docker rm -f -v "$API" "$DB" >/dev/null 2>&1 || true
  docker network rm "$NET" "$NET_INTERNAL" >/dev/null 2>&1 || true
  docker rmi "$IMG_BEFORE" "$IMG_AFTER" >/dev/null 2>&1 || true
}
trap cleanup EXIT

psql_db() { docker exec -i "$DB" psql -X -q -v ON_ERROR_STOP=1 -U "$DB_USER" -d "$DB_NAME" "$@"; }
export PSQL="docker exec -i $DB psql -U $DB_USER -d $DB_NAME"

# wait_log PATTERN COUNT: wait until the API log has COUNT lines matching PATTERN.
wait_log() {
  local pattern="$1" count="$2" waited=0
  while :; do
    local n
    n=$(docker logs "$API" 2>/dev/null | grep -c -E "$pattern" || true)
    [ "$n" -ge "$count" ] && return 0
    if ! docker ps -q --filter "name=^${API}$" | grep -q .; then
      log "API container exited while waiting for: $pattern ($(container_state))"
      return 1
    fi
    if [ "$waited" -ge "$TIMEOUT" ]; then
      log "timed out after ${TIMEOUT}s waiting for: $pattern"
      return 1
    fi
    sleep 2
    waited=$((waited + 2))
  done
}

# container_state: whether the kernel OOM-killed the API, read before the
# container is removed. When docker inspect fails, the line says so and has no
# oom_killed key, so report.py fails the run instead of reading "not killed".
container_state() {
  docker inspect -f 'oom_killed={{.State.OOMKilled}} exit_code={{.State.ExitCode}} restart_count={{.RestartCount}} memory_limit_bytes={{.HostConfig.Memory}} memory_swap_bytes={{.HostConfig.MemorySwap}}' "$API" 2>/dev/null \
    || echo "inspect_failed=1"
}

# start_api IMAGE NETWORK PHASE_DIR: the API with the production container
# settings that matter here (read-only root, tmpfs /tmp, no capabilities, the
# memory limit and GOMEMLIMIT of the compose files).
start_api() {
  local image="$1" network="$2" dir="$3"
  mkdir -p "$dir"
  docker run -d --name "$API" --network "$network" \
    --read-only --tmpfs /tmp --cap-drop ALL --security-opt no-new-privileges:true \
    "${MEM_ARGS[@]}" \
    -v "$(host_path "$dir"):/bench" \
    -e DATABASE_URL="$DSN" -e APP_ENV=bench -e LOG_LEVEL=info \
    -e INGEST_INTERVAL_MIN=1440 -e BOUNDARY_LOADER_ENABLED=true \
    "$image" >/dev/null
}

# sample_memory: VmRSS and VmHWM (kB) of the API (PID 1) every 0.25 s. The
# container's own clock is used so samples line up with its log timestamps;
# busybox date has whole seconds only, so /proc/uptime is recorded too and
# report.py places each sample at uptime + the median (epoch - uptime) + 0.5 s.
sample_memory() {
  docker exec -d "$API" sh -c 'while :; do
      printf "%s %s %s %s\n" "$(date -u +%s)" "$(cut -d" " -f1 /proc/uptime)" \
        "$(awk "/^VmRSS/{print \$2}" /proc/1/status)" "$(awk "/^VmHWM/{print \$2}" /proc/1/status)" >> /bench/mem.txt
      usleep 250000
    done'
}

# stop_api PHASE_DIR also records the container's cgroup memory figures (what
# the limit is enforced on: memory.peak is the cgroup's high-water mark, and
# memory.events counts oom_kill) and its OOM state.
stop_api() {
  local dir="$1"
  docker logs "$API" >"$dir/api.log" 2>&1 || true
  # A failed exec or an unreadable file leaves memory.peak or oom_kill
  # missing or n/a, which report.py treats as a failure (fail-closed).
  docker exec "$API" sh -c 'for f in memory.max memory.peak memory.current; do printf "%s %s\n" "$f" "$(cat /sys/fs/cgroup/$f 2>/dev/null || echo n/a)"; done
      sed "s/^/memory.events./" /sys/fs/cgroup/memory.events 2>/dev/null' >"$dir/cgroup.txt" 2>/dev/null \
    || echo "exec_failed 1" >>"$dir/cgroup.txt"
  docker stop -t 20 "$API" >/dev/null 2>&1 || true
  docker logs "$API" >"$dir/api.log" 2>&1 || true
  container_state >"$dir/container-state.txt"
  docker rm -f "$API" >/dev/null 2>&1 || true
}

# ── Images ────────────────────────────────────────────────────────────────────
log "bench $ID: building $IMG_AFTER from the working tree"
docker build -q -t "$IMG_AFTER" "$(host_path "$REPO/api")" >/dev/null
log "building $IMG_BEFORE from $BEFORE_REF ($(git -C "$REPO" rev-parse --short "$BEFORE_REF"))"
BEFORE_SRC="$(abs "$(mktemp -d)")"
git -C "$REPO" archive --format=tar "$BEFORE_REF" api | tar -x -C "$BEFORE_SRC"
docker build -q -t "$IMG_BEFORE" "$(host_path "$BEFORE_SRC/api")" >/dev/null
rm -rf "$BEFORE_SRC"
{
  echo "bench_id=$ID"
  echo "after=$(git -C "$REPO" rev-parse HEAD)$(git -C "$REPO" diff --quiet HEAD -- api || echo '+dirty')"
  echo "before=$BEFORE_REF $(git -C "$REPO" rev-parse "$BEFORE_REF")"
  echo "postgis_image=$POSTGIS_IMAGE"
  echo "api_memory=$API_MEMORY api_gomemlimit=$API_GOMEMLIMIT"
  echo "host=$(uname -srm); docker $(docker version --format '{{.Server.Version}}'); cpus $(docker info --format '{{.NCPU}}'); mem $(docker info --format '{{.MemTotal}}')"
} >"$OUT/versions.txt"

# ── Database ──────────────────────────────────────────────────────────────────
docker network create "$NET" >/dev/null
docker network create --internal "$NET_INTERNAL" >/dev/null
docker run -d --name "$DB" --network "$NET" --network-alias db -p "127.0.0.1:$PORT:5432" \
  -e POSTGRES_USER="$DB_USER" -e POSTGRES_PASSWORD="$DB_PASS" -e POSTGRES_DB="$DB_NAME" \
  "$POSTGIS_IMAGE" >/dev/null
docker network connect --alias db "$NET_INTERNAL" "$DB"
for _ in $(seq 1 60); do
  docker exec "$DB" pg_isready -U "$DB_USER" -d "$DB_NAME" >/dev/null 2>&1 && break
  sleep 1
done
sleep 3 # the image restarts postgres once after init

# ── before ────────────────────────────────────────────────────────────────────
log "phase before: $BEFORE_REF loads its manifest and ingests NG/GH"
start_api "$IMG_BEFORE" "$NET" "$OUT/before"
wait_log '"msg":"boundary load complete"' 1
wait_log '"msg":"ingestion: run (complete|failed)"' 2
stop_api "$OUT/before"

# ── probes + snapshot ─────────────────────────────────────────────────────────
log "phase probes"
psql_db -f - <"$REPO/scripts/boundaries/equivalence-probes.sql" >"$OUT/probes.txt"
bash "$REPO/scripts/boundaries/equivalence.sh" snapshot "$OUT/before.tsv" | tee -a "$OUT/run.log"

# ── load ──────────────────────────────────────────────────────────────────────
log "phase load: every manifest entry"
start_api "$IMG_AFTER" "$NET" "$OUT/load"
sleep 1
sample_memory
wait_log '"msg":"boundary load complete"' 1
wait_log '"msg":"ingestion: run (complete|failed)"' 2
stop_api "$OUT/load"

# ── after + compare ───────────────────────────────────────────────────────────
log "phase after"
bash "$REPO/scripts/boundaries/equivalence.sh" snapshot "$OUT/after.tsv" | tee -a "$OUT/run.log"
# compare exits 1 when any label changed and 2 on an error. Loading countries
# that were outlines is expected to change labels (task 4.3 explains each), so
# CHANGED fails the run only with EXPECT_EQUIVALENT=1 (an NG/GH-only load,
# task 3.7); an error always does.
eq_rc=0
bash "$REPO/scripts/boundaries/equivalence.sh" compare "$OUT/before.tsv" "$OUT/after.tsv" >"$OUT/equivalence.txt" || eq_rc=$?
tail -n 2 "$OUT/equivalence.txt" | tee -a "$OUT/run.log"
if [ "$eq_rc" -gt 1 ] || { [ "$eq_rc" -eq 1 ] && [ "${EXPECT_EQUIVALENT:-0}" = 1 ]; }; then
  FAILURES="$FAILURES equivalence(exit $eq_rc)"
fi
# Every event whose label changed, with where it is and every unit it touches,
# so each change can be explained (task 4.3).
awk '$1 ~ /^[0-9a-f-]{36}$/ && /->/ { print $1 }' "$OUT/equivalence.txt" >"$OUT/changed-ids.txt"
{
  echo "CREATE TEMP TABLE changed(id uuid);"
  echo "COPY changed FROM STDIN;"
  cat "$OUT/changed-ids.txt"
  echo '\.'
  cat <<'SQL'
SELECT e.id, e.source_id, e.geom_type,
       round(ST_X(ST_PointOnSurface(e.geom))::numeric, 4) AS lon, round(ST_Y(ST_PointOnSurface(e.geom))::numeric, 4) AS lat,
       coalesce(e.country_name, '<null>') AS country, coalesce(e.state_name, '<null>') AS state,
       (SELECT string_agg(a.country_code || ':' || a.adm_name || ':' || round(a.area_m2 / 1e6) || 'km2', ' ' ORDER BY a.area_m2)
          FROM admin_boundaries a WHERE a.adm_level = 1 AND ST_Intersects(e.geom, a.geom)) AS adm1_touched,
       (SELECT string_agg(a.country_code, ' ' ORDER BY a.area_m2)
          FROM admin_boundaries a WHERE a.adm_level = 0 AND ST_Intersects(e.geom, a.geom)) AS adm0_touched
FROM events e JOIN changed c USING (id)
ORDER BY e.source_id;
SQL
} | psql_db -A -F "$(printf '\t')" >"$OUT/changed-events.tsv"
# Events that lost their country: the distance to the three nearest country
# outlines. This measures how far a point is from each file; it does not say
# whether the point is on land or water (there is no land mask here).
{
  echo "CREATE TEMP TABLE changed(id uuid);"
  echo "COPY changed FROM STDIN;"
  cat "$OUT/changed-ids.txt"
  echo '\.'
  cat <<'SQL'
SELECT e.source_id, round(ST_X(ST_PointOnSurface(e.geom))::numeric, 4) AS lon,
       round(ST_Y(ST_PointOnSurface(e.geom))::numeric, 4) AS lat,
       (SELECT string_agg(a.country_code || ' ' || round(ST_Distance(e.geom::geography, a.geom::geography)) || 'm', ', '
                          ORDER BY ST_Distance(e.geom::geography, a.geom::geography))
          FROM (SELECT * FROM admin_boundaries WHERE adm_level = 0 ORDER BY geom <-> e.geom LIMIT 3) a) AS nearest_adm0
FROM events e JOIN changed c USING (id)
WHERE e.country_name IS NULL
ORDER BY e.source_id;
SQL
} | psql_db -A -F "$(printf '\t')" >"$OUT/lost-country.tsv"
psql_db -A -F $'\t' -c "SELECT country_code, country_name, levels, source, unit_count, vintage, loaded_at, failed_at, last_error FROM boundary_sources ORDER BY country_code" >"$OUT/boundary_sources.tsv"
psql_db -A -F $'\t' -c "SELECT country_code, status, started_at, completed_at, events_fetched, events_stored FROM ingestion_runs ORDER BY started_at" >"$OUT/ingestion_runs.tsv" || true

# ── second start, no internet ─────────────────────────────────────────────────
log "phase second: unchanged manifest, network without internet"
start_api "$IMG_AFTER" "$NET_INTERNAL" "$OUT/second"
wait_log '"msg":"boundary load complete"' 1
stop_api "$OUT/second"

# ── spot check ────────────────────────────────────────────────────────────────
log "phase spot"
spot_rc=0
bash "$REPO/scripts/boundaries/spot-check.sh" >"$OUT/spot-check.txt" 2>&1 || spot_rc=$?
tail -n 1 "$OUT/spot-check.txt" | tee -a "$OUT/run.log"
[ "$spot_rc" -eq 0 ] || FAILURES="$FAILURES spot-check(exit $spot_rc)"

# report.py exits 1 when a country failed to load or the second start did
# anything but skip.
report_rc=0
"$PY" -I "$HERE/report.py" "$OUT" | tee -a "$OUT/run.log" || report_rc=$?
[ "$report_rc" -eq 0 ] || FAILURES="$FAILURES report(exit $report_rc)"

# The raw evidence report.py reads, so the reports can be regenerated.
# Relative paths: MSYS tar reads a C:/ archive path as a remote host.
# run.log names OUT_DIR, which is a local path; the archive gets a copy without it.
sed "s#$OUT#<OUT_DIR>#g" "$OUT/run.log" >"$OUT/run-redacted.log"
(cd "$OUT" && tar -czf raw.tar.gz versions.txt run-redacted.log probes.txt before.tsv after.tsv equivalence.txt \
  changed-ids.txt changed-events.tsv lost-country.tsv boundary_sources.tsv ingestion_runs.tsv spot-check.txt \
  before/api.log load/api.log load/mem.txt second/api.log \
  before/cgroup.txt load/cgroup.txt second/cgroup.txt \
  before/container-state.txt load/container-state.txt second/container-state.txt)
if [ -n "$FAILURES" ]; then
  log "FAILED:$FAILURES ($OUT)"
  exit 1
fi
log "done: $OUT"
