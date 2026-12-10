-- Migration: 000022_boundary_sources_hdx_resource
-- Purpose: record which HDX resource a country's boundaries were downloaded
--   from, now that the loader resolves the download link at load time.
-- Milestone: feature-continental-coverage (decision of 2026-12-10, amending
--   P7: resolve the link, pin the content).
-- Data quality: schema only; no row changes meaning. Rows loaded before this
--   migration keep NULL in both columns until their next load.
--
-- Every HDX COD-AB refresh (2026-11-23 and 2026-12-08 so far) replaces a
-- dataset's zip with a new resource, and the resource id is part of the
-- download link, so a pinned link went 404 at the next refresh. The manifest
-- now names an HDX entry's dataset and resource name; the loader asks HDX's
-- package_show for that resource's current link, downloads it, and still
-- verifies member_sha256. archive_url keeps holding the link the file came
-- from (for an HDX entry, the one resolved at load time).
--
--   hdx_resource_id             the HDX resource id the link belonged to
--   hdx_resource_last_modified  HDX's last_modified for that resource (UTC)
--
-- Both are NULL for a geoBoundaries outline, whose fixed snapshot link has
-- no HDX resource.
--
-- Replayable per developers-go.md §11.4: IF NOT EXISTS throughout.

ALTER TABLE boundary_sources ADD COLUMN IF NOT EXISTS hdx_resource_id TEXT;
ALTER TABLE boundary_sources ADD COLUMN IF NOT EXISTS hdx_resource_last_modified TIMESTAMPTZ;
