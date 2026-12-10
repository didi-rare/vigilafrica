#!/usr/bin/env bash
# Old pinned content against new content (re-pin review, decision of
# 2026-12-10): which stored-event labels a re-pin of the boundary manifest
# changes, and nothing else.
#
# run.sh compares a whole first load against the NG/GH-only state; once HDX
# has replaced a file, the old pinned content can no longer be downloaded, so
# this script starts from a database that already holds it (for example a
# copy of a local PostGIS volume loaded before the refresh, with the
# equivalence probes and real events in it) and loads only the re-pinned
# countries over it:
#
#   1. snapshot "before" (scripts/boundaries/equivalence.sh) on the old content;
#   2. build the API from this checkout with its manifest restricted to
#      COUNTRIES, start it on that database with the boundary loader on;
#   3. wait for "boundary load complete", snapshot "after" and compare.
#
#   scripts/bench-boundary-load/repin-equivalence.sh DB_CONTAINER DB_USER DB_NAME OUT_DIR
#
# DB_CONTAINER is a running PostGIS container holding the old content (its
# database is migrated forward by the API: work on a copy). Environment:
#   COUNTRIES   comma-separated manifest codes to load (default NG,GH)
#   BENCH_ID    suffix for the image, container and network names
#   API_MEMORY / API_GOMEMLIMIT  as in run.sh (default 1g / 768MiB)
#   LOAD_TIMEOUT_S  how long to wait for the load (default 900)
#
# FOR A LOCAL MACHINE ONLY. Exits 2 on an error; the comparison's own result
# (EQUIVALENT or CHANGED) is in OUT_DIR/equivalence.txt and is not a failure:
# a re-pin is expected to change some labels, and each change is explained.
#
# Requires: bash, docker, git, python3 (run as `python -I`).

set -euo pipefail
export MSYS_NO_PATHCONV=1

DBC="${1:?usage: $0 DB_CONTAINER DB_USER DB_NAME OUT_DIR}"
DB_USER="${2:?}"
DB_NAME="${3:?}"
OUT="${4:?}"
COUNTRIES="${COUNTRIES:-NG,GH}"
ID="${BENCH_ID:-$(date +%s)$RANDOM}"
API_MEMORY="${API_MEMORY:-1g}"
API_GOMEMLIMIT="${API_GOMEMLIMIT:-768MiB}"
TIMEOUT="${LOAD_TIMEOUT_S:-900}"
PY="${PYTHON:-python}"

abs() { (cd "$1" && (pwd -W 2>/dev/null || pwd)); }
HERE="$(abs "$(dirname "$0")")"
REPO="$(abs "$HERE/../..")"
IMG="vigil-repin-api:$ID"
API="vigil-repin-api-$ID"
NET="vigil-repin-net-$ID"
host_path() { if command -v cygpath >/dev/null 2>&1; then cygpath -w "$1"; else printf '%s' "$1"; fi; }

mkdir -p "$OUT"
if [ -n "$(ls -A "$OUT")" ]; then
  echo "OUT_DIR $OUT must be empty" >&2
  exit 2
fi
OUT="$(abs "$OUT")"
log() { printf '%s %s\n' "$(date -u +%H:%M:%S)" "$*" | tee -a "$OUT/run.log" >&2; }
SRC="$(abs "$(mktemp -d)")"
cleanup() {
  docker rm -f "$API" >/dev/null 2>&1 || true
  docker network disconnect "$NET" "$DBC" >/dev/null 2>&1 || true
  docker network rm "$NET" >/dev/null 2>&1 || true
  docker rmi "$IMG" >/dev/null 2>&1 || true
  rm -rf "$SRC"
}
trap cleanup EXIT

# ── Image with the manifest restricted to COUNTRIES ───────────────────────────
cp -r "$REPO/api" "$SRC/api"
"$PY" -I - "$SRC/api/internal/boundaries/manifest.json" "$COUNTRIES" <<'PY'
import json, sys
path, codes = sys.argv[1], set(sys.argv[2].split(","))
doc = json.load(open(path, encoding="utf-8"))
kept = [e for e in doc["countries"] if e["code"] in codes]
missing = codes - {e["code"] for e in kept}
if missing:
    sys.exit(f"not in the manifest: {sorted(missing)}")
doc["countries"] = kept
open(path, "w", encoding="utf-8").write(json.dumps(doc, ensure_ascii=False, indent=1) + "\n")
PY
{
  echo "repin_id=$ID"
  echo "checkout=$(git -C "$REPO" rev-parse HEAD)$(git -C "$REPO" diff --quiet HEAD -- api || echo '+dirty')"
  echo "countries=$COUNTRIES"
  echo "db_container=$DBC"
  echo "api_memory=$API_MEMORY api_gomemlimit=$API_GOMEMLIMIT"
} >"$OUT/versions.txt"
log "building $IMG (manifest: $COUNTRIES)"
docker build -q -t "$IMG" "$(host_path "$SRC/api")" >/dev/null

# ── before ────────────────────────────────────────────────────────────────────
export PSQL="docker exec -i $DBC psql -U $DB_USER -d $DB_NAME"
docker exec -i "$DBC" psql -X -q -A -t -U "$DB_USER" -d "$DB_NAME" \
  -c "SELECT country_code, member_sha256, unit_count, loaded_at FROM boundary_sources ORDER BY 1" >"$OUT/boundary_sources-before.tsv"
bash "$REPO/scripts/boundaries/equivalence.sh" snapshot "$OUT/before.tsv" | tee -a "$OUT/run.log"

# ── load ──────────────────────────────────────────────────────────────────────
docker network create "$NET" >/dev/null
docker network connect --alias db "$NET" "$DBC"
MEM_ARGS=()
[ "$API_MEMORY" = none ] || MEM_ARGS+=(--memory "$API_MEMORY" --memory-swap "$API_MEMORY")
[ "$API_GOMEMLIMIT" = none ] || MEM_ARGS+=(-e "GOMEMLIMIT=$API_GOMEMLIMIT")
PASS="$(docker exec "$DBC" printenv POSTGRES_PASSWORD 2>/dev/null || true)"
log "starting the API on $DBC"
docker run -d --name "$API" --network "$NET" --read-only --tmpfs /tmp --cap-drop ALL \
  --security-opt no-new-privileges:true "${MEM_ARGS[@]}" \
  -e DATABASE_URL="postgres://$DB_USER:$PASS@db:5432/$DB_NAME?sslmode=disable" \
  -e APP_ENV=bench -e LOG_LEVEL=info -e INGEST_INTERVAL_MIN=1440 -e BOUNDARY_LOADER_ENABLED=true \
  "$IMG" >/dev/null
waited=0
until docker logs "$API" 2>&1 | grep -q '"msg":"boundary load complete"'; do
  if ! docker ps -q --filter "name=^${API}$" | grep -q .; then
    docker logs "$API" >"$OUT/api.log" 2>&1 || true
    log "API exited before the load completed"
    exit 2
  fi
  [ "$waited" -ge "$TIMEOUT" ] && { docker logs "$API" >"$OUT/api.log" 2>&1; log "timed out"; exit 2; }
  sleep 2
  waited=$((waited + 2))
done
docker stop -t 20 "$API" >/dev/null
docker logs "$API" >"$OUT/api.log" 2>&1 || true

# ── after + compare ───────────────────────────────────────────────────────────
bash "$REPO/scripts/boundaries/equivalence.sh" snapshot "$OUT/after.tsv" | tee -a "$OUT/run.log"
docker exec -i "$DBC" psql -X -q -A -t -U "$DB_USER" -d "$DB_NAME" \
  -c "SELECT country_code, member_sha256, unit_count, hdx_resource_id, hdx_resource_last_modified, loaded_at, last_error FROM boundary_sources ORDER BY 1" >"$OUT/boundary_sources-after.tsv"
eq_rc=0
bash "$REPO/scripts/boundaries/equivalence.sh" compare "$OUT/before.tsv" "$OUT/after.tsv" >"$OUT/equivalence.txt" || eq_rc=$?
tail -n 2 "$OUT/equivalence.txt" | tee -a "$OUT/run.log"
[ "$eq_rc" -le 1 ] || { log "equivalence compare errored ($eq_rc)"; exit 2; }
# Every changed event, with where it is and every ADM1 unit it now touches.
awk '$1 ~ /^[0-9a-f-]{36}$/ && /->/ { print $1 }' "$OUT/equivalence.txt" >"$OUT/changed-ids.txt"
{
  echo "CREATE TEMP TABLE changed(id uuid);"
  echo "COPY changed FROM STDIN;"
  cat "$OUT/changed-ids.txt"
  echo '\.'
  cat <<'SQL'
SELECT e.source_id, e.geom_type,
       round(ST_X(ST_PointOnSurface(e.geom))::numeric, 4) AS lon, round(ST_Y(ST_PointOnSurface(e.geom))::numeric, 4) AS lat,
       coalesce(e.country_name, '<null>') AS country, coalesce(e.state_name, '<null>') AS state,
       (SELECT string_agg(a.country_code || ':' || a.adm_name || ':' || round(a.area_m2 / 1e6) || 'km2', ' ' ORDER BY a.area_m2)
          FROM admin_boundaries a WHERE a.adm_level = 1 AND ST_Intersects(e.geom, a.geom)) AS adm1_touched
FROM events e JOIN changed c USING (id)
ORDER BY e.source_id;
SQL
} | docker exec -i "$DBC" psql -X -q -A -F "$(printf '\t')" -U "$DB_USER" -d "$DB_NAME" >"$OUT/changed-events.tsv"
log "done: $OUT"
