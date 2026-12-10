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

  it('refuse an unknown licence', () => {
    const broken: BoundaryManifest = { countries: [{ ...manifest.countries[0], license: 'cc-by-nc-4.0' }] }
    expect(() => deriveBoundaryCredits(broken)).toThrow(/unknown licence/)
  })
})
