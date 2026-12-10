// Offline tests for manifest-boxes.mjs. Run: node --test scripts/eonet-density/
import assert from 'node:assert/strict'
import { test } from 'node:test'

import { countryBoxes, ingestedBoxes, loadManifest } from './manifest-boxes.mjs'

test('NG and GH boxes are the manifest values the ingester uses', () => {
  const [ng, gh] = countryBoxes(['NG', 'GH'])
  // spec §1, decided 2026-11-25 (P5): extent plus 0.1 degrees, rounded outward;
  // the extents of HDX's 2026-12 files (re-pinned 2026-12-10)
  assert.deepEqual(ng, { code: 'NG', name: 'Nigeria', bbox: [2.56, 4.17, 14.78, 14.01] })
  assert.deepEqual(gh, { code: 'GH', name: 'Ghana', bbox: [-3.36, 4.63, 1.31, 11.27] })
})

test('an unknown country is an error, not an empty measurement', () => {
  assert.throws(() => countryBoxes(['NG', 'XX']), /XX is not in the boundary manifest/)
})

test('ingested boxes are the 54 enabled adm1 entries', () => {
  const boxes = ingestedBoxes()
  assert.equal(boxes.length, 54)
  const codes = boxes.map((b) => b.code)
  // Western Sahara stays disabled; the former outlines are named states since 2026-12-10.
  assert.ok(!codes.includes('EH'), 'EH')
  for (const nowIngested of ['BW', 'BI', 'CD', 'TZ']) assert.ok(codes.includes(nowIngested), nowIngested)
})

test('a box without four numbers is refused', () => {
  const bad = [{ code: 'XA', name: 'X', levels: 'adm1', enabled: true, bbox: [1, 2, 3] }]
  assert.throws(() => countryBoxes(['XA'], bad), /no usable bbox/)
  assert.ok(loadManifest().length >= 55)
})
