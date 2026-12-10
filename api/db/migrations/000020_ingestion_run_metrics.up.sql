-- Migration: 000020_ingestion_run_metrics
-- Purpose: record, per country run, the HTTP requests it issued and the
--   scheduler run it belonged to.
-- Milestone: feature-continental-coverage (task 5.11).
-- Data quality: no data changes meaning. Existing rows keep NULL in the new
--   columns: their request counts were never measured and are not invented.
--
-- At 46 countries the GDACS request allowance, its deadline and the country
-- pause are set from a 24-hour staging measurement
-- (scripts/bench-continental-ingest/), which needs per run and per country:
-- run time, EONET requests, GDACS requests and status. ingestion_runs already
-- holds the times, counts and status of each country run; these columns add
-- the request counts and scheduler_run_started_at, the start of the scheduler
-- run (one value shared by every country in it), which groups country runs
-- into scheduler runs without guessing from gaps.
--
-- Replayable per developers-go.md §11.4.

ALTER TABLE ingestion_runs ADD COLUMN IF NOT EXISTS eonet_requests INTEGER;
ALTER TABLE ingestion_runs ADD COLUMN IF NOT EXISTS gdacs_requests INTEGER;
ALTER TABLE ingestion_runs ADD COLUMN IF NOT EXISTS scheduler_run_started_at TIMESTAMPTZ;
ALTER TABLE ingestion_runs DROP CONSTRAINT IF EXISTS ingestion_runs_requests_nonnegative;
ALTER TABLE ingestion_runs ADD CONSTRAINT ingestion_runs_requests_nonnegative
    CHECK ((eonet_requests IS NULL OR eonet_requests >= 0) AND (gdacs_requests IS NULL OR gdacs_requests >= 0));
