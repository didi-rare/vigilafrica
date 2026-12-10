# Scripts

Maintenance and data-preparation utilities for VigilAfrica.

## boundaries/ — the boundary manifest (feature-continental-coverage)

Countries are added by a manifest entry, not a migration. The API's boundary
loader (`api/internal/boundaries`) downloads each entry at run time.

```bash
# Build or refresh one country's entry in api/internal/boundaries/manifest.json
python -I scripts/boundaries/boundary_manifest.py build --iso3 NGA --code NG --name Nigeria

# Build or refresh one country-outline (adm0) entry from geoBoundaries gbOpen
# ADM0, full resolution (the shapefile-only countries)
python -I scripts/boundaries/boundary_manifest.py build-adm0 --iso3 BWA --code BW --name Botswana

# Survey every African country (task 2.1): writes scripts/boundaries/survey.csv,
# survey.md and, with --iso-3166-2, survey-names.csv (every ADM1 name with no
# exact ISO 3166-2 match). --write-manifest writes every entry it builds.
# iso_3166-2.json is Debian iso-codes' data/iso_3166-2.json.
python -I scripts/boundaries/boundary_manifest.py survey --cache-dir <dir outside the repo> \
    --iso-3166-2 <path>/iso_3166-2.json --write-manifest

# Re-download every entry and verify member_sha256 (run on every manifest PR)
python -I scripts/boundaries/boundary_manifest.py verify

# Spot check (task 4.4): one point per enabled country against its expected
# ISO 3166-2 name (fixture: scripts/boundaries/spot-check.tsv). Read-only.
PSQL='docker exec -i <db> psql -U <user> -d <db>' scripts/boundaries/spot-check.sh

# Re-derive every spot-check.tsv expectation offline: the pinned ISO 3166-2 file
# (Debian iso-codes at 1880312d, SHA-256 checked), each row's ISO code and name,
# one row per enabled country, and (with the survey cache) that each point falls
# in the HDX unit the row names. Exits 1 on any mismatch.
curl -o iso_3166-2.json https://salsa.debian.org/iso-codes-team/iso-codes/-/raw/1880312d69497c24bcad8c7792e468c7d3945b6d/data/iso_3166-2.json
python -I scripts/boundaries/verify_spot_check.py --iso-3166-2 iso_3166-2.json --cache-dir <survey cache>
python -I scripts/boundaries/test_verify_spot_check.py

# Offline tests for the script's helpers
python -I scripts/boundaries/test_boundary_manifest.py

# Before/after check of unit counts and stored-event names around a load
scripts/boundaries/equivalence.sh snapshot before.tsv   # see the script header

# LOCAL databases only: 16,625 deterministic probe events (a 0.1-degree grid
# over the old NG and GH boxes, plus 130 polygons) so the comparison covers
# borders and coasts, not only where real events fell. Removal is in its header.
psql "$DATABASE_URL" -f scripts/boundaries/equivalence-probes.sql
```

The manifest is validated offline in CI by
`api/internal/boundaries/manifest_test.go`. `generate_boundary_migration.py`
below is how migration 000010 was built; new countries do not use it.

## bench-boundary-load/ — first-load cost of the whole manifest (task 4.2)

`scripts/bench-boundary-load/run.sh OUT_DIR` builds the API image from this
checkout and from `origin/development`, starts a throwaway PostGIS, loads
NG and GH plus real NG/GH events with the old image, adds the equivalence
probes, then loads the full manifest with the new image while sampling the API
process's memory, re-runs the equivalence comparison (task 4.3), starts again
with no internet to prove an unchanged manifest downloads nothing, and runs the
spot check. `report.py` writes `per-country.csv` and `summary.md` (wall time,
transaction time, archive and member size and peak RSS per country; total
first-run time; peak VmHWM). Local machines only; see the script header.

## bench-continental-ingest/ — continental ingestion per run and per country (task 5.11)

`report.py` reads `ingestion_runs` (read only) for a time window and reports,
per scheduler run and per country, run time, EONET and GDACS requests, events
fetched and stored, statuses, the share of degraded country-runs (acceptance:
under 10% over 24 hours on staging) and whether any country neared the lease or
a run overlapped the next. Needs migration `000020` (request counts and the
scheduler run on each row).

```bash
# Staging, after promotion: 24 hours, read only (psql in the database container)
python -I scripts/bench-continental-ingest/report.py \
  --psql "docker exec -i <postgres container> psql -U <user> -d <db>" \
  --since 2026-12-01T00:00:00Z --hours 24 --out /tmp/continental-24h --check
# Or with a read-only DSN (psql on PATH), or only the API's base URL
# (--base-url: polls /health; statuses and degraded share only)
python -I scripts/bench-continental-ingest/test_report.py   # offline tests
```

`run-local.sh OUT_DIR` measures it locally: the real API image under the
staging memory limit, a throwaway PostGIS, the full boundary load, then a few
one-minute runs against real EONET and GDACS; it also records `/health` and
`/ready`, the API's memory (`memory.py`), and the `/health` query time at a
year of runs (`health-query-year.sql`, rolled back). Local machines only.

## eonet-density/ — EONET density measurements

The Nigeria and Ghana boxes come from the boundary manifest through
`manifest-boxes.mjs` (task 5.12), not from copies in each script.
`node --test scripts/eonet-density/` runs its offline tests.

## generate_boundary_migration.py

Converts an HDX COD Admin Boundaries GeoJSON file into a VigilAfrica PostgreSQL migration.

**When to use**: Adding a new country or replacing simplified boundary rectangles with production-quality HDX polygons.

**Requirements**: Python 3.9+, no external dependencies.

**Usage**:

```bash
python scripts/generate_boundary_migration.py \
  --input path/to/gha_admbnda_adm1.geojson \
  --country-code GH \
  --country-name Ghana \
  --migration-number 000008
```

**Output**: `api/db/migrations/000008_boundary_GH.up.sql`

**Where to get the GeoJSON**:

1. Go to [data.humdata.org](https://data.humdata.org/)
2. Search for "COD Admin Boundaries [Country Name]"
3. Download the GeoJSON for ADM1 level
4. Verify it is a FeatureCollection with Polygon or MultiPolygon geometries

**After generating**:

1. Review the output SQL — check row count matches expected ADM1 count
2. Apply: `migrate -database $DATABASE_URL -path api/db/migrations up 1`
3. Verify: `SELECT COUNT(*) FROM admin_boundaries WHERE country_code = 'GH';`
4. Check enrichment rate via `GET /v1/enrichment-stats`

See also: `openspec/specs/vigilafrica/country-onboarding-template.md` §1.4

### Regenerate the existing NG + GH boundaries (review shortcut for `000010_replace_boundary_data.up.sql`)

Reviewers of a boundary migration shouldn't read 2.3MB of WKT. Verify by
regenerating from HDX instead:

```bash
mkdir -p .tmp-hdx && cd .tmp-hdx

# 1. Download both HDX COD zips via the CKAN API
for slug in nga gha; do
  url=$(curl -sS "https://data.humdata.org/api/3/action/package_show?id=cod-ab-${slug}" \
    | python3 -c "import json,sys;print([r['url'] for r in json.load(sys.stdin)['result']['resources'] if r['format'].lower()=='geojson'][0])")
  curl -sSL --max-time 120 -o "${slug}.zip" "$url"
done

# 2. Extract the ADM1 GeoJSONs
python3 -c "import zipfile; zipfile.ZipFile('nga.zip').extract('nga_admin1.geojson'); zipfile.ZipFile('gha.zip').extract('gha_admin1.geojson')"

cd ..

# 3. Generate per-country SQL
python3 scripts/generate_boundary_migration.py \
  --input .tmp-hdx/nga_admin1.geojson --country-code NG --country-name Nigeria \
  --migration-number 000010 --output-dir .tmp-hdx

python3 scripts/generate_boundary_migration.py \
  --input .tmp-hdx/gha_admin1.geojson --country-code GH --country-name Ghana \
  --migration-number 000010 --output-dir .tmp-hdx

# 4. The INSERT VALUES tuples inside .tmp-hdx/000010_boundary_{NG,GH}.up.sql
#    should match the corresponding INSERT sections in the committed
#    api/db/migrations/000010_replace_boundary_data.up.sql byte-for-byte.
#    Use `diff` to compare the two INSERT sections if you need certainty.

# 5. Cleanup
rm -rf .tmp-hdx
```

### Tests

```bash
python3 scripts/generate_boundary_migration_test.py
```

The test exercises property auto-detection, WKT emission for Polygon and
MultiPolygon, and SQL escaping using a small synthetic GeoJSON fixture.
