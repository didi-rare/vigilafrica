-- Migration: 000018_boundary_vintage_text (down)
-- Purpose: vintage back to DATE; drop license and attribution.
-- Milestone: feature-continental-coverage.
-- Data quality: a year-only vintage has no day to convert to, and none is
--   invented: the load records of those countries (geoBoundaries outlines) are
--   cleared, which makes the loader reload them on its next run. Their
--   boundaries and event names stay in admin_boundaries and events.

ALTER TABLE boundary_sources DROP COLUMN IF EXISTS attribution;
ALTER TABLE boundary_sources DROP COLUMN IF EXISTS license;

DELETE FROM boundary_sources WHERE vintage ~ '^[0-9]{4}$';

ALTER TABLE boundary_sources DROP CONSTRAINT IF EXISTS boundary_sources_vintage_format;

DO $$
BEGIN
    IF (SELECT data_type FROM information_schema.columns
        WHERE table_name = 'boundary_sources' AND column_name = 'vintage') = 'text' THEN
        ALTER TABLE boundary_sources
            ALTER COLUMN vintage TYPE DATE USING vintage::date;
    END IF;
END $$;
