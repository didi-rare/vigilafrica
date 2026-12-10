/// <reference types="node" />
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'

import { describe, expect, it } from 'vitest'

import credits from './boundaryCredits.json'
import { DISPUTED_AREAS_NOTICE } from './dataSources'

// The disputed-areas notice (decision P20) states facts about the loaded
// boundaries: which areas two countries' files both hold, that their polygons
// tie exactly (so migration 000022's tie-break decides), and which country the
// rule gives them. Those facts come from the committed bench evidence of the
// re-pin, the cross-country overlaps over 100 km2 after a full load. A future
// re-pin re-runs scripts/bench-boundary-load/run.sh, commits its results and
// points OVERLAPS at them; this test then fails until the notice matches.
const OVERLAPS = resolve(
  process.cwd(), '..', 'scripts', 'bench-boundary-load', 'results-2026-12-10-limited-mirror', 'overlaps.tsv',
)

// The notice's names for the areas as the HDX files name them.
const NOTICE_AREA: Record<string, string> = {
  'Hala\'ib Triangle': 'Hala’ib',
  Abyei: 'Abyei',
  'Ilemi Triangle': 'Ilemi',
}

type Overlap = { a: string; aName: string; b: string; bName: string; tie: boolean; winner: string }

function readOverlaps(): Overlap[] {
  const lines = readFileSync(OVERLAPS, 'utf8').split(/\r?\n/).filter((l) => l && !l.startsWith('('))
  const [header, ...rows] = lines.map((l) => l.split('\t'))
  const col = (name: string) => header.indexOf(name)
  return rows.map((r) => ({
    a: r[col('a_cc')], aName: r[col('a_name')], b: r[col('b_cc')], bName: r[col('b_name')],
    tie: r[col('exact_tie')] === 't', winner: r[col('probe_winner')].split(':')[0],
  }))
}

const countryName = (code: string) => credits.find((c) => c.code === code)?.name

describe('disputed-areas notice', () => {
  it('matches the overlaps the re-pinned boundaries hold', () => {
    const overlaps = readOverlaps()
    expect(overlaps.map((o) => o.aName).sort()).toEqual(Object.keys(NOTICE_AREA).sort())
    for (const o of overlaps) {
      // The same unit in both files, with identical polygons: the tie-break,
      // not the area, decides, and it picks the alphabetically first code.
      expect(o.bName).toBe(o.aName)
      expect(o.tie).toBe(true)
      expect(o.a < o.b).toBe(true)
      expect(o.winner).toBe(o.a)
      expect(DISPUTED_AREAS_NOTICE).toContain(`${NOTICE_AREA[o.aName]} (${countryName(o.a)} and ${countryName(o.b)})`)
    }
    expect(DISPUTED_AREAS_NOTICE).toContain('ISO code comes first alphabetically')
  })
})
