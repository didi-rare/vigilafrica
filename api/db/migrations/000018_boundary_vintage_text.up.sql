-- Migration: 000018_boundary_vintage_text
-- Purpose: store a boundary source's vintage as the source states it, its
--   licence and attribution, and an attempt marker (the crash-loop guard).
-- Milestone: feature-continental-coverage (spec §1 `vintage`).
-- Data quality: no data changes meaning. A DATE becomes its YYYY-MM-DD text.
--
-- HDX publishes a reference period that ends on a day (YYYY-MM-DD).
-- geoBoundaries publishes boundaryYearRepresented in years only, so a DATE
-- column forced the manifest to invent a day for every geoBoundaries outline.
-- vintage becomes TEXT holding either YYYY-MM-DD or YYYY.
--
-- license and attribution (decided 2026-11-29: attribute everything) record
-- the manifest entry's licence id and the notice its source asks for, so a
-- loaded country's provenance carries its terms. Nullable: rows loaded before
-- this migration get them on their next load, and a failure-only row has none.
--
-- attempt_entry_sha256 and attempt_started_at mark a load that started and has
-- not recorded a load or a failure. Under a hard memory limit an OOM kill
-- mid-country records nothing; without the marker the restarted loader would
-- try the same country first, die again and loop, with ingestion behind it.
-- A row may now hold only a marker, so the load-or-failure check accepts it.
--
-- Replayable per developers-go.md §11.4: the type change runs only while the
-- column is still a date, and the constraint is dropped before it is added.

DO $$
BEGIN
    IF (SELECT data_type FROM information_schema.columns
        WHERE table_name = 'boundary_sources' AND column_name = 'vintage') = 'date' THEN
        ALTER TABLE boundary_sources
            ALTER COLUMN vintage TYPE TEXT USING to_char(vintage, 'YYYY-MM-DD');
    END IF;
END $$;

ALTER TABLE boundary_sources DROP CONSTRAINT IF EXISTS boundary_sources_vintage_format;
ALTER TABLE boundary_sources ADD CONSTRAINT boundary_sources_vintage_format
    CHECK (vintage IS NULL OR vintage ~ '^[0-9]{4}(-[0-9]{2}-[0-9]{2})?$');

ALTER TABLE boundary_sources ADD COLUMN IF NOT EXISTS license TEXT;
ALTER TABLE boundary_sources ADD COLUMN IF NOT EXISTS attribution TEXT;

ALTER TABLE boundary_sources ADD COLUMN IF NOT EXISTS attempt_entry_sha256 TEXT;
ALTER TABLE boundary_sources ADD COLUMN IF NOT EXISTS attempt_started_at TIMESTAMPTZ;
ALTER TABLE boundary_sources DROP CONSTRAINT IF EXISTS boundary_sources_load_or_failure;
ALTER TABLE boundary_sources ADD CONSTRAINT boundary_sources_load_or_failure
    CHECK (entry_sha256 IS NOT NULL OR failed_entry_sha256 IS NOT NULL OR attempt_entry_sha256 IS NOT NULL);
ALTER TABLE boundary_sources DROP CONSTRAINT IF EXISTS boundary_sources_attempt_complete;
ALTER TABLE boundary_sources ADD CONSTRAINT boundary_sources_attempt_complete
    CHECK ((attempt_entry_sha256 IS NULL) = (attempt_started_at IS NULL));
