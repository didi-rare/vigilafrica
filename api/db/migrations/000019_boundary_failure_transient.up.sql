-- Migration: 000019_boundary_failure_transient
-- Purpose: record whether a boundary load failure was transient, so the loader
--   can retry a download blip sooner than a deterministic failure.
-- Milestone: feature-continental-coverage (task 5.1, loader retry split).
-- Data quality: no data changes meaning. Existing failures read as not
--   transient, which keeps the retry window they were recorded under.
--
-- Once ingestion follows the loaded boundaries (task 5.1), an enabled country
-- that has never loaded is not ingested. Every failure waited the full
-- BOUNDARY_RETRY_HOURS (24 h), so one HDX timeout on a fresh database kept a
-- country unserved for a day. failed_transient marks a failure whose cause was
-- the network or the server (timeout, connection reset, DNS, HTTP 5xx or 429);
-- such a failure waits BOUNDARY_TRANSIENT_RETRY_MINUTES instead. A checksum,
-- size or parse failure is deterministic and keeps the long window.
--
-- Replayable per developers-go.md §11.4.

ALTER TABLE boundary_sources ADD COLUMN IF NOT EXISTS failed_transient BOOLEAN NOT NULL DEFAULT false;
