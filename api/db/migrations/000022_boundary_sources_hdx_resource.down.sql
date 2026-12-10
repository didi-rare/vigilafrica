-- Reverses 000022_boundary_sources_hdx_resource. Which HDX resource each
-- country was loaded from is lost; archive_url still holds the link it came
-- from. Replayable: IF EXISTS.
ALTER TABLE boundary_sources DROP COLUMN IF EXISTS hdx_resource_last_modified;
ALTER TABLE boundary_sources DROP COLUMN IF EXISTS hdx_resource_id;
