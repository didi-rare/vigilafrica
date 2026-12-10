// Per-country boundary credits, derived from the API's boundary manifest
// (api/internal/boundaries/manifest.json) so the national sources the site
// credits are the ones the manifest records, never a hand-copied list.
//
// boundaryCredits.json is the derived list the site ships. Regenerate it with
// `npm run gen:boundary-credits` after a manifest change;
// boundaryCredits.test.ts fails when it is out of step with the manifest.

export type LicenceId = 'cc-by-igo' | 'cc-by-4.0' | 'odbl-1.0' | 'public-domain' | 'cc-by-sa-3.0'

export type Licence = { label: string; href?: string }

// The licence vocabulary of the manifest (api/internal/boundaries/manifest.go
// Licenses), with the licence text to link to. Public domain has none.
export const LICENCES: Record<LicenceId, Licence> = {
  'cc-by-igo': { label: 'CC BY-IGO 3.0', href: 'https://creativecommons.org/licenses/by/3.0/igo/' },
  'cc-by-4.0': { label: 'CC BY 4.0', href: 'https://creativecommons.org/licenses/by/4.0/' },
  'odbl-1.0': { label: 'ODbL 1.0', href: 'https://opendatacommons.org/licenses/odbl/1-0/' },
  'public-domain': { label: 'Public domain' },
  'cc-by-sa-3.0': { label: 'CC BY-SA 3.0', href: 'https://creativecommons.org/licenses/by-sa/3.0/' },
}

export type BoundaryCredit = {
  code: string
  name: string
  source: 'hdx-cod-ab' | 'geoboundaries'
  licence: LicenceId
  // The national or underlying source the attribution names.
  nationalSource: string
  // Where the material is: the country's COD-AB dataset page on HDX, or the
  // geoBoundaries file loaded (a content-addressed snapshot).
  materialUrl: string
  // The data is OpenStreetMap's, so the credit adds "© OpenStreetMap
  // contributors" and the ODbL (decided 2026-12-10, P21): true when the
  // licence is ODbL or the stated source is OpenStreetMap, whatever licence
  // the publisher put on the file (HDX labels Algeria's OSM data CC BY-IGO).
  osm: boolean
}

type ManifestEntry = {
  code: string
  name: string
  source: string
  // geoBoundaries entries: the fixed snapshot link.
  archive_url?: string
  // HDX entries: the dataset name (cod-ab-<iso3>); the loader resolves the
  // download link at load time, so the credit links the dataset page.
  hdx_dataset?: string
  member?: string
  license: string
  attribution: string
}

export type BoundaryManifest = { countries: ManifestEntry[] }

const HDX_SOURCE = /Source: (.+?)\. Published by .+ on the Humanitarian Data Exchange/
const GB_SOURCE = /Source: (.+?)\. Licence:/

// The same rule as scripts/boundaries/boundary_manifest.py osm_sourced.
const OSM_SOURCE = /openstreetmap|\bOSM\b/i
export const OSM_NOTICE = '© OpenStreetMap contributors'

// osmCredit: whether an entry's credit must name OpenStreetMap, and a check
// that the manifest's attribution already does.
function osmCredit(e: ManifestEntry, licence: LicenceId, source: string): boolean {
  const osm = licence === 'odbl-1.0' || OSM_SOURCE.test(source)
  if (osm && !e.attribution.includes(OSM_NOTICE)) {
    throw new Error(`${e.code}: OpenStreetMap data, but the attribution lacks "${OSM_NOTICE}"`)
  }
  return osm
}

function isLicenceId(id: string): id is LicenceId {
  return Object.hasOwn(LICENCES, id)
}

// deriveBoundaryCredits throws on an entry it cannot credit, so a manifest
// change that breaks the attribution shape fails the test and the generator.
export function deriveBoundaryCredits(manifest: BoundaryManifest): BoundaryCredit[] {
  return manifest.countries.map((e) => {
    if (!isLicenceId(e.license)) {
      throw new Error(`${e.code}: unknown licence ${e.license}`)
    }
    if (e.source === 'hdx-cod-ab') {
      const m = HDX_SOURCE.exec(e.attribution)
      if (!m || !e.hdx_dataset || !/^[a-z0-9_-]{2,100}$/.test(e.hdx_dataset)) {
        throw new Error(`${e.code}: cannot read the national source or dataset from the manifest`)
      }
      return {
        code: e.code, name: e.name, source: 'hdx-cod-ab', licence: e.license,
        nationalSource: m[1], materialUrl: `https://data.humdata.org/dataset/${e.hdx_dataset}`,
        osm: osmCredit(e, e.license, m[1]),
      }
    }
    if (e.source === 'geoboundaries') {
      const m = GB_SOURCE.exec(e.attribution)
      if (!m || !e.archive_url) {
        throw new Error(`${e.code}: cannot read the source from the manifest`)
      }
      return {
        code: e.code, name: e.name, source: 'geoboundaries', licence: e.license,
        nationalSource: m[1], materialUrl: e.archive_url,
        osm: osmCredit(e, e.license, m[1]),
      }
    }
    throw new Error(`${e.code}: unknown source ${e.source}`)
  })
}
