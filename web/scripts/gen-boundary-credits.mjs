// Writes src/data/boundaryCredits.json from the API's boundary manifest, with
// the same derivation the site's test checks (src/data/boundaryCredits.ts).
// Run from web/: npm run gen:boundary-credits (Node with type stripping, 22.18+).
import { readFileSync, writeFileSync } from 'node:fs'
import { dirname, join } from 'node:path'
import { fileURLToPath } from 'node:url'

import { deriveBoundaryCredits } from '../src/data/boundaryCredits.ts'

const here = dirname(fileURLToPath(import.meta.url))
const manifestPath = join(here, '..', '..', 'api', 'internal', 'boundaries', 'manifest.json')
const outPath = join(here, '..', 'src', 'data', 'boundaryCredits.json')

const credits = deriveBoundaryCredits(JSON.parse(readFileSync(manifestPath, 'utf8')))
writeFileSync(outPath, JSON.stringify(credits, null, 2) + '\n')
console.log(`wrote ${credits.length} credits to src/data/boundaryCredits.json`)
