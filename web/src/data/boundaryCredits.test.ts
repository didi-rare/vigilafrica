/// <reference types="node" />
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'

import { describe, expect, it } from 'vitest'

import credits from './boundaryCredits.json'
import { LICENCES, deriveBoundaryCredits, type BoundaryManifest } from './boundaryCredits'

// The API's manifest, read from disk so the site never ships it: the test only
// checks that the committed credits are derived from it. Vitest runs from web/.
const manifest = JSON.parse(
  readFileSync(resolve(process.cwd(), '..', 'api', 'internal', 'boundaries', 'manifest.json'), 'utf8'),
) as BoundaryManifest

describe('boundary credits', () => {
  it('are the credits the manifest yields (run npm run gen:boundary-credits after a manifest change)', () => {
    expect(credits).toEqual(deriveBoundaryCredits(manifest))
  })

  it('credit every manifest entry, with a known licence and a national source', () => {
    expect(credits.map((c) => c.code)).toEqual(manifest.countries.map((e) => e.code))
    for (const c of credits) {
      expect(Object.keys(LICENCES)).toContain(c.licence)
      expect(c.nationalSource.trim()).not.toBe('')
      expect(c.materialUrl).toMatch(/^https:\/\//)
    }
  })

  it('refuse an entry whose attribution does not name its source', () => {
    const broken: BoundaryManifest = {
      countries: [{
        ...manifest.countries[0],
        attribution: 'Published somewhere. Licence: CC BY-IGO 3.0.',
      }],
    }
    expect(() => deriveBoundaryCredits(broken)).toThrow(/national source/)
  })

  it('link an HDX entry to the dataset page it names', () => {
    const hdx = manifest.countries.find((e) => e.source === 'hdx-cod-ab')!
    const [credit] = deriveBoundaryCredits({ countries: [{ ...hdx, hdx_dataset: 'cod-ab-xyz' }] })
    expect(credit.materialUrl).toBe('https://data.humdata.org/dataset/cod-ab-xyz')
    expect(() => deriveBoundaryCredits({ countries: [{ ...hdx, hdx_dataset: undefined }] })).toThrow(/dataset/)
  })

  // No manifest entry is a geoBoundaries file since 2026-12-10, but the schema
  // still allows one: a synthetic entry keeps that path tested.
  it('link a geoBoundaries entry to its fixed file and read its source', () => {
    const gb = {
      code: 'XG', name: 'Xgland', source: 'geoboundaries', license: 'public-domain',
      archive_url: 'https://www.geoboundaries.org/data/snapshots/abc/gbOpen/XGL/ADM0/x.geojson',
      attribution: 'Xgland ADM0 (geoBoundaries gbOpen). Source: Natural Earth. Licence: public domain.',
    }
    const [credit] = deriveBoundaryCredits({ countries: [gb] })
    expect(credit).toEqual({
      code: 'XG', name: 'Xgland', source: 'geoboundaries', licence: 'public-domain',
      nationalSource: 'Natural Earth', materialUrl: gb.archive_url, osm: false,
    })
    expect(() => deriveBoundaryCredits({ countries: [{ ...gb, archive_url: undefined }] })).toThrow(/source/)
  })

  // P21: the OpenStreetMap credit follows the stated source, not only the
  // licence id, so OSM data labelled anything else still gets it.
  it('credit OpenStreetMap for an OSM-sourced entry whatever its licence', () => {
    const hdx = manifest.countries.find((e) => e.code === 'NG')!
    const base = hdx.attribution.replace(/Source: .+?\. Published by/, 'Source: OpenStreetMap. Published by')
    const osm = { ...hdx, code: 'XO', attribution: `${base} Contains OpenStreetMap data: © OpenStreetMap contributors.` }
    expect(deriveBoundaryCredits({ countries: [osm] })[0]).toMatchObject({ licence: 'cc-by-igo', osm: true })
    expect(() => deriveBoundaryCredits({ countries: [{ ...osm, attribution: base }] })).toThrow(/OpenStreetMap/)
    expect(deriveBoundaryCredits({ countries: [hdx] })[0].osm).toBe(false)
    expect(credits.filter((c) => c.osm).map((c) => c.code)).toEqual(['DZ'])
  })

  it('refuse an unknown licence', () => {
    const broken: BoundaryManifest = { countries: [{ ...manifest.countries[0], license: 'cc-by-nc-4.0' }] }
    expect(() => deriveBoundaryCredits(broken)).toThrow(/unknown licence/)
  })
})
