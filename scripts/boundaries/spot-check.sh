#!/usr/bin/env bash
# Boundary spot check (feature-continental-coverage task 4.4).
#
# For each row of spot-check.tsv (next to this script), find the admin unit a
# point resolves to with the enrichment trigger's own rule (000013: ADM1 by
# ST_Intersects, smallest area_m2 then id; ADM0 when no ADM1 matches) and
# compare it with the expected name.
#
#   kind adm1    PASS when the point's ADM1 unit has the row's country code and
#                its name is expected_name (taken from ISO 3166-2, an
#                independent source) or one of the `|`-separated aliases (the
#                HDX spelling, where it differs legitimately).
#   kind report  printed only: where a point in a disputed or uncovered area
#                resolves (the survey's "territory in no file" list).
#
# Run it against a database the loader has filled:
#
#   PSQL='docker exec -i <db-container> psql -U <user> -d <db>' scripts/boundaries/spot-check.sh
#
# The database is reached through $PSQL (default `psql "$DATABASE_URL"`).
# Read-only (one SELECT), so it is safe on staging. Exits 1 when any adm1 row
# fails or a manifest country with an adm1 row is missing.

set -euo pipefail

PSQL="${PSQL:-psql \"\$DATABASE_URL\"}"
FIXTURE="${FIXTURE:-$(dirname "$0")/spot-check.tsv}"

# Tab-separated, header line, '#' comments. Quotes are doubled for SQL.
values=$(awk -F'\t' '
  NR == 1 || /^#/ || NF < 7 { next }
  {
    for (i = 1; i <= 9; i++) gsub("\047", "\047\047", $i)
    printf "%s(\047%s\047, \047%s\047, \047%s\047, %s, %s, \047%s\047, \047%s\047, \047%s\047)", sep, $1, $2, $3, $4, $5, $6, $7, $8
    sep = ",\n"
  }' "$FIXTURE")

sql="
WITH p(code, kind, place, lon, lat, iso, expected, aliases) AS (VALUES
$values
), r AS (
  SELECT p.*, a1.country_code AS got_code, a1.adm_name AS got_state,
         coalesce(a1.country_name, a0.country_name) AS got_country
  FROM p
  LEFT JOIN LATERAL (
    SELECT country_code, country_name, adm_name FROM admin_boundaries
    WHERE adm_level = 1 AND ST_Intersects(ST_SetSRID(ST_MakePoint(p.lon, p.lat), 4326), geom)
    ORDER BY area_m2 ASC, id ASC LIMIT 1) a1 ON true
  LEFT JOIN LATERAL (
    SELECT country_name FROM admin_boundaries
    WHERE adm_level = 0 AND ST_Intersects(ST_SetSRID(ST_MakePoint(p.lon, p.lat), 4326), geom)
    ORDER BY area_m2 ASC, id ASC LIMIT 1) a0 ON a1.country_name IS NULL
)
SELECT CASE WHEN kind = 'report' THEN 'REPORT'
            WHEN got_code = code AND (got_state = expected OR got_state = ANY(string_to_array(aliases, '|'))) THEN 'PASS'
            ELSE 'FAIL' END,
       code, place, lon || ',' || lat, iso, expected, coalesce(nullif(aliases, ''), '-'),
       coalesce(got_country, '<no country>') || ' / ' || coalesce(got_state, '<no state>')
FROM r ORDER BY kind, code, place;
"

tab=$'\t'
out=$(printf '%s\n' "$sql" | eval "$PSQL -X -q -A -t -v ON_ERROR_STOP=1 -F '$tab'" | tr -d '\r')
printf 'result\tcode\tplace\tlon,lat\tiso_3166_2\texpected\taliases\tgot (country / state)\n'
printf '%s\n' "$out"

# Every country holding ADM1 rows must have an adm1 row in the fixture, or a
# report row when it has no ISO 3166-2 subdivisions to check against (Western
# Sahara, a disabled entry).
loaded=$(printf '%s\n' "SELECT DISTINCT country_code FROM admin_boundaries WHERE adm_level = 1 ORDER BY 1;" |
  eval "$PSQL -X -q -A -t -v ON_ERROR_STOP=1" | tr -d '\r')
missing=""
for c in $loaded; do
  awk -F'\t' -v c="$c" '$1 == c && ($2 == "adm1" || $2 == "report") { found = 1 } END { exit !found }' "$FIXTURE" || missing="$missing $c"
done

pass=$(printf '%s\n' "$out" | grep -c '^PASS' || true)
fail=$(printf '%s\n' "$out" | grep -c '^FAIL' || true)
[ -n "$missing" ] && echo "countries with ADM1 rows but no adm1 fixture row:$missing"
if [ "$fail" -gt 0 ] || [ -n "$missing" ]; then
  echo "RESULT: $pass passed, $fail failed${missing:+, missing:$missing}"
  exit 1
fi
echo "RESULT: $pass passed, 0 failed"
