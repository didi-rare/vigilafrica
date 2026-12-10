-- Make the enrichment trigger's tie-break independent of load order.
--
-- Problem
--   000013 orders intersecting polygons by area_m2 ASC, id ASC. id is the
--   SERIAL primary key, so among polygons of exactly equal area the one
--   inserted first wins. The boundary loader deletes and re-inserts a
--   country's rows on every reload, giving them new, higher ids. HDX's
--   2026-12 releases put the same disputed area in two countries' files
--   (Abyei in Sudan and South Sudan, Hala'ib in Egypt and Sudan, Ilemi in
--   Kenya and South Sudan; scripts/boundaries/repin-2026-12-10/README.md). Where
--   two such copies have exactly equal area, an event inside them was labelled
--   with whichever country happened to load first, and reloading that country
--   flipped every such event to the other one.
--
-- Rule (feature-continental-coverage decision of 2026-12-10)
--   The smallest polygon still wins. Among polygons of exactly equal area, the
--   lowest ISO 3166-1 country code wins, then the lowest unit name, then id.
--   id is reached only by rows with the same country and name, which give the
--   same label whichever is picked. The country-code order is a
--   neutral, stable rule, not a view on any dispute: it only decides exact
--   ties, and it gives the same answer whatever order countries are loaded in.
--
-- Same plan as 000013: the GIST index on geom finds the candidates, and the
-- handful that intersect are sorted in memory; no index is added.

CREATE OR REPLACE FUNCTION trg_enrich_event_location()
RETURNS TRIGGER AS $$
BEGIN
    IF NEW.geom IS NOT NULL THEN
        -- Prefer the most specific administrative level: match a state (ADM1).
        SELECT adm_name, country_name
        INTO NEW.state_name, NEW.country_name
        FROM admin_boundaries
        WHERE adm_level = 1
          AND ST_Intersects(NEW.geom, geom)
        ORDER BY area_m2 ASC, country_code ASC, adm_name ASC, id ASC
        LIMIT 1;

        -- Fall back to country (ADM0) when no state matched. Labels border
        -- spillover from neighbours we ingest but hold no states for, and
        -- rescues any point that falls in a gap between real ADM1 polygons.
        -- state_name is deliberately left NULL -- we do not invent a state.
        IF NEW.country_name IS NULL THEN
            SELECT country_name
            INTO NEW.country_name
            FROM admin_boundaries
            WHERE adm_level = 0
              AND ST_Intersects(NEW.geom, geom)
            ORDER BY area_m2 ASC, country_code ASC, adm_name ASC, id ASC
            LIMIT 1;
        END IF;
    END IF;

    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

DROP TRIGGER IF EXISTS enrich_event_location_trigger ON events;
CREATE TRIGGER enrich_event_location_trigger
BEFORE INSERT OR UPDATE OF geom ON events
FOR EACH ROW
EXECUTE FUNCTION trg_enrich_event_location();
