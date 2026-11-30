-- Migration: 000021_ingestion_runs_latest_index
-- Purpose: keep /health's latest-run-per-country lookup bounded by the number
--   of countries, not by the length of the run history.
-- Milestone: feature-continental-coverage (review of the continental
--   ingestion PR).
-- Data quality: schema only; no row changes.
--
-- /health (and the container healthcheck, every 15 seconds) reads the latest
-- completed run of every country. With 46 countries ingested hourly the table
-- grows by about 400,000 rows a year, and the former DISTINCT ON read all of
-- them: 117 ms at one year (scripts/bench-continental-ingest/). The query now
-- walks this partial index once per country (a loose index scan): the next
-- country code, then that country's latest completed run. 'running' rows are
-- left out of the index because the query never reads them.
--
-- Measured (health-query-year.sql, 402,960 rows): the loose index scan takes
-- p99 1.8 ms on this index and p99 1.8 ms on 000007's non-partial
-- idx_ingestion_runs_country_started, so the speed comes from the query. This
-- index keeps 'running' rows out of the probes (the country walk is then an
-- index-only scan), at the cost of one more index on a table that gets 46
-- inserts and 46 updates an hour.
--
-- Replayable per developers-go.md §11.4.

CREATE INDEX IF NOT EXISTS idx_ingestion_runs_completed_country_started
    ON ingestion_runs (country_code, started_at DESC)
    WHERE status <> 'running';
