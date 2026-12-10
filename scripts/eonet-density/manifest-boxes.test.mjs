// Offline tests for manifest-boxes.mjs. Run: node --test scripts/eonet-density/
import assert from 'node:assert/strict'
import { test } from 'node:test'

import { countryBoxes, ingestedBoxes, loadManifest } from './manifest-boxes.mjs'

test('NG and GH boxes are the manifest values the ingester uses', () => {
  const [ng, gh] = countryBoxes(['NG', 'GH'])
  // spec §1, decided 2026-11-25 (P5): extent plus 0.1 degrees, rounded outward
  assert.deepEqual(ng, { code: 'NG', name: 'Nigeria', bbox: [2.56, 4.17, 14.78, 14.0] })
  assert.deepEqual(gh, { code: 'GH', name: 'Ghana', bbox: [-3.37, 4.64, 1.31, 11.28] })
})

test('an unknown country is an error, not an empty measurement', () => {
  assert.throws(() => countryBoxes(['NG', 'XX']), /XX is not in the boundary manifest/)
})

test('ingested boxes are the 46 enabled adm1 entries', () => {
  const boxes = ingestedBoxes()
  assert.equal(boxes.length, 46)
  const codes = boxes.map((b) => b.code)
  for (const notIngested of ['EH', 'BW', 'BI', 'TZ']) assert.ok(!codes.includes(notIngested), notIngested)
})

test('a box without four numbers is refused', () => {
  const bad = [{ code: 'XA', name: 'X', levels: 'adm1', enabled: true, bbox: [1, 2, 3] }]
  assert.throws(() => countryBoxes(['XA'], bad), /no usable bbox/)
  assert.ok(loadManifest().length >= 55)
})
