-- How /health's per-country query behaves after a year of hourly runs at 46
-- countries (46 x 24 x 365 = 402,960 rows), against the throwaway bench
-- database only (run-local.sh). Everything is rolled back.
--
-- /health runs GetLastIngestionRunAllCountries (DISTINCT ON over every
-- completed run) and GetLastIngestionRun on every call, and the container
-- healthcheck calls /health every 15 seconds.
BEGIN;
INSERT INTO ingestion_runs (started_at, completed_at, status, events_fetched, events_stored, country_code)
SELECT now() - make_interval(hours => h), now() - make_interval(hours => h) + interval '2 seconds',
       'success', 3, 3, chr(65 + c / 26) || chr(65 + c % 26)
FROM generate_series(1, 24 * 365) AS h, generate_series(0, 45) AS c;
ANALYZE ingestion_runs;
SELECT count(*) AS rows_in_ingestion_runs FROM ingestion_runs;

\echo 'GetLastIngestionRunAllCountries (/health last_ingestion_by_country):'
EXPLAIN (ANALYZE, BUFFERS, TIMING)
SELECT DISTINCT ON (country_code)
    id, country_code, started_at, completed_at, status, events_fetched, events_stored, error, created_at
FROM ingestion_runs
WHERE status <> 'running'
ORDER BY country_code, started_at DESC;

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
ROLLBACK;
