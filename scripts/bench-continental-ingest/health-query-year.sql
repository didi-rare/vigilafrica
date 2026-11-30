-- How /health's per-country query behaves after a year of hourly runs at 46
-- countries (46 x 24 x 365 = 402,960 rows), against the throwaway bench
-- database only (run-local.sh, or by hand against a migrated throwaway
-- PostGIS). Everything is rolled back.
--
-- /health and /ready run GetLastIngestionRunAllCountries and
-- GetLastIngestionRun on every call, and the container healthcheck calls
-- /health every 15 seconds. api-contract.md asks /health for under 100 ms at
-- p99.
--
-- loose_last_runs is the query in queries.go: a loose index scan over the
-- partial index idx_ingestion_runs_completed_country_started (migration
-- 000021), one probe per country. distinct_last_runs is the DISTINCT ON it
-- replaced, which read every completed run. Each is shown with EXPLAIN
-- ANALYZE, then timed over repeated executions (server side: no network, no
-- JSON), then the loose scan is timed again with the partial index dropped,
-- leaving only idx_ingestion_runs_country_started (migration 000007).
--
--   docker exec -i DB psql -X -q -v ON_ERROR_STOP=1 -U USER -d DB \
--     < scripts/bench-continental-ingest/health-query-year.sql
BEGIN;
INSERT INTO ingestion_runs (started_at, completed_at, status, events_fetched, events_stored, country_code)
SELECT now() - make_interval(hours => h), now() - make_interval(hours => h) + interval '2 seconds',
       'success', 3, 3, chr(65 + c / 26) || chr(65 + c % 26)
FROM generate_series(1, 24 * 365) AS h, generate_series(0, 45) AS c;
ANALYZE ingestion_runs;
SELECT count(*) AS rows_in_ingestion_runs FROM ingestion_runs;

CREATE TEMP VIEW loose_last_runs AS
WITH RECURSIVE codes(country_code) AS (
    (SELECT country_code FROM ingestion_runs
     WHERE status <> 'running'
     ORDER BY country_code LIMIT 1)
    UNION ALL
    SELECT (SELECT r.country_code FROM ingestion_runs r
            WHERE r.status <> 'running' AND r.country_code > c.country_code
            ORDER BY r.country_code LIMIT 1)
    FROM codes c
    WHERE c.country_code IS NOT NULL
)
SELECT l.id, l.country_code, l.started_at, l.completed_at, l.status,
       l.events_fetched, l.events_stored, l.error, l.created_at
FROM codes c
CROSS JOIN LATERAL (
    SELECT id, country_code, started_at, completed_at, status, events_fetched, events_stored, error, created_at
    FROM ingestion_runs r
    WHERE r.country_code = c.country_code AND r.status <> 'running'
    ORDER BY r.started_at DESC
    LIMIT 1
) l
WHERE c.country_code IS NOT NULL;

CREATE TEMP VIEW distinct_last_runs AS
SELECT DISTINCT ON (country_code)
    id, country_code, started_at, completed_at, status, events_fetched, events_stored, error, created_at
FROM ingestion_runs
WHERE status <> 'running'
ORDER BY country_code, started_at DESC;

-- latency(view, n): n executions of the view, in milliseconds.
CREATE FUNCTION pg_temp.latency(view text, n int) RETURNS TABLE (runs int, rows_per_run bigint, p50_ms numeric, p99_ms numeric, max_ms numeric)
LANGUAGE plpgsql AS $$
DECLARE
    t0 timestamptz;
    got bigint;
    ms float8[] := '{}';
BEGIN
    FOR i IN 1..n LOOP
        t0 := clock_timestamp();
        EXECUTE format('SELECT count(*) FROM %I', view) INTO got;
        ms := ms || (extract(epoch FROM clock_timestamp() - t0) * 1000)::float8;
    END LOOP;
    RETURN QUERY
    SELECT n, got,
           round((percentile_cont(0.5) WITHIN GROUP (ORDER BY m))::numeric, 3),
           round((percentile_cont(0.99) WITHIN GROUP (ORDER BY m))::numeric, 3),
           round(max(m)::numeric, 3)
    FROM unnest(ms) AS m;
END $$;

\echo 'GetLastIngestionRunAllCountries (/health last_ingestion_by_country), as in queries.go:'
EXPLAIN (ANALYZE, BUFFERS, TIMING) SELECT * FROM loose_last_runs;
SELECT * FROM pg_temp.latency('loose_last_runs', 500);

\echo 'The DISTINCT ON it replaced (for comparison):'
EXPLAIN (ANALYZE, BUFFERS, TIMING) SELECT * FROM distinct_last_runs;
SELECT * FROM pg_temp.latency('distinct_last_runs', 30);

\echo 'ListADM1CountryCodes (run start, /ready ingested list, /health boundaries.not_ingested):'
EXPLAIN (ANALYZE, BUFFERS, TIMING)
SELECT DISTINCT country_code FROM admin_boundaries
WHERE adm_level = 1 ORDER BY country_code;

\echo 'GetLastIngestionRun (/health last_ingestion):'
EXPLAIN (ANALYZE, BUFFERS, TIMING)
SELECT id, country_code, started_at, completed_at, status, events_fetched, events_stored, error, created_at
FROM ingestion_runs
WHERE status <> 'running'
ORDER BY started_at DESC
LIMIT 1;

\echo 'The loose index scan with the partial index dropped (only 000007 index left):'
DROP INDEX idx_ingestion_runs_completed_country_started;
EXPLAIN (ANALYZE, BUFFERS, TIMING) SELECT * FROM loose_last_runs;
SELECT * FROM pg_temp.latency('loose_last_runs', 500);
ROLLBACK;
