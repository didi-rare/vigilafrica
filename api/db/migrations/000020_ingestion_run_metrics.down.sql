-- Reverses 000020_ingestion_run_metrics. The recorded request counts are lost.
ALTER TABLE ingestion_runs DROP CONSTRAINT IF EXISTS ingestion_runs_requests_nonnegative;
ALTER TABLE ingestion_runs DROP COLUMN IF EXISTS scheduler_run_started_at;
ALTER TABLE ingestion_runs DROP COLUMN IF EXISTS gdacs_requests;
ALTER TABLE ingestion_runs DROP COLUMN IF EXISTS eonet_requests;
