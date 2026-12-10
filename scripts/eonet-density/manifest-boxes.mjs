// Country boxes for the density scripts, read from the boundary manifest
// (api/internal/boundaries/manifest.json), the same file the ingester reads
// (feature-continental-coverage task 5.12). Before this, every script carried
// its own copy of the Nigeria and Ghana boxes "mirroring DefaultCountries",
// kept in sync by hand; one copy was already wrong once (measure.mjs header).
//
// The box of an entry is what the ingester sends to EONET for that country:
// the ADM1 file's extent plus 0.1 degrees, rounded outward (spec §1).

import { readFileSync } from 'node:fs'
import { dirname, join } from 'node:path'
import { fileURLToPath } from 'node:url'

export const MANIFEST_PATH = join(dirname(fileURLToPath(import.meta.url)), '..', '..', 'api', 'internal', 'boundaries', 'manifest.json')

export function loadManifest(path = MANIFEST_PATH) {
  const doc = JSON.parse(readFileSync(path, 'utf8'))
  if (doc.schema_version !== 1 || !Array.isArray(doc.countries)) {
    throw new Error(`${path}: not a schema_version 1 manifest`)
  }
  return doc.countries
}

function toBox(e) {
  if (!Array.isArray(e.bbox) || e.bbox.length !== 4 || !e.bbox.every(Number.isFinite)) {
    throw new Error(`manifest entry ${e.code} has no usable bbox`)
  }
  return { code: e.code, name: e.name, bbox: [...e.bbox] }
}

// countryBoxes(['NG', 'GH']) -> [{ code, name, bbox }] in the order asked.
// Throws for a code the manifest does not have, so a script never silently
// measures nothing.
export function countryBoxes(codes, countries = loadManifest()) {
  return codes.map((code) => {
    const e = countries.find((c) => c.code === code)
    if (!e) throw new Error(`country ${code} is not in the boundary manifest`)
    return toBox(e)
  })
}

// ingestedBoxes() -> the boxes of every country the ingester fetches once its
// boundaries are loaded: enabled `adm1` entries, in manifest order.
export function ingestedBoxes(countries = loadManifest()) {
  return countries.filter((c) => c.enabled === true && c.levels === 'adm1').map(toBox)
}
