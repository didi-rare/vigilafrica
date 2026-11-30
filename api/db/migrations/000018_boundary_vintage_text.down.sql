-- Migration: 000018_boundary_vintage_text (down)
-- Purpose: vintage back to DATE; drop license, attribution and the attempt marker.
-- Milestone: feature-continental-coverage.
-- Data quality: a year-only vintage has no day to convert to, and none is
--   invented: the load records of those countries (geoBoundaries outlines) are
--   cleared, which makes the loader reload them on its next run. Their
--   boundaries and event names stay in admin_boundaries and events.

-- Rows that hold only an attempt marker have no meaning under 000017's check.
DELETE FROM boundary_sources WHERE entry_sha256 IS NULL AND failed_entry_sha256 IS NULL;
ALTER TABLE boundary_sources DROP CONSTRAINT IF EXISTS boundary_sources_attempt_complete;
ALTER TABLE boundary_sources DROP CONSTRAINT IF EXISTS boundary_sources_load_or_failure;
ALTER TABLE boundary_sources ADD CONSTRAINT boundary_sources_load_or_failure
    CHECK (entry_sha256 IS NOT NULL OR failed_entry_sha256 IS NOT NULL);
ALTER TABLE boundary_sources DROP COLUMN IF EXISTS attempt_started_at;
ALTER TABLE boundary_sources DROP COLUMN IF EXISTS attempt_entry_sha256;
ALTER TABLE boundary_sources DROP COLUMN IF EXISTS attribution;
ALTER TABLE boundary_sources DROP COLUMN IF EXISTS license;

ALTER TABLE boundary_sources DROP CONSTRAINT IF EXISTS boundary_sources_vintage_format;

-- Replayable: the year-only delete and the type change run only while the
-- column is still text (a DATE has no `~` operator, so an unguarded delete
-- would fail on a second down).
DO $$
BEGIN
    IF (SELECT data_type FROM information_schema.columns
        WHERE table_name = 'boundary_sources' AND column_name = 'vintage') = 'text' THEN
        DELETE FROM boundary_sources WHERE vintage ~ '^[0-9]{4}$';
        ALTER TABLE boundary_sources
            ALTER COLUMN vintage TYPE DATE USING vintage::date;
    END IF;
END $$;
