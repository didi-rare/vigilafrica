-- Reverses 000019_boundary_failure_transient. A transient failure becomes an
-- ordinary one, so it waits BOUNDARY_RETRY_HOURS like any other.
ALTER TABLE boundary_sources DROP COLUMN IF EXISTS failed_transient;
