# Re-pin review, 2026-12-10

HDX's 2026-12-08 refresh changed every HDX COD-AB ADM1 member the manifest pins (46 of 46 compared;
DR Congo's could not be compared, see below). Under decision P14 the loader now resolves each link at
load time, but the content is still pinned (P7), so no HDX country loads on a fresh database until the
manifest is re-pinned. The review first stopped for maintainer decisions (the brief's rule then:
stop if the new files are simplified). The maintainer decided all four on 2026-12-10, as listed at
the end, and the manifest was re-pinned the same day: the committed `api/internal/boundaries/manifest.json`
and `scripts/boundaries/survey.*` are that re-pin. This directory is the evidence the decisions were
made on; its survey and `manifest-candidate.json` are the pre-decision state.

## Files

| file | what it is |
|---|---|
| `survey.csv`, `survey.md`, `survey-names.csv` | `boundary_manifest.py survey` of 2026-12-10 against HDX's current resources (resolved through `package_show`, resource ids and `last_modified` recorded). Kept here, not in `scripts/boundaries/`, because `licence_test.go` treats that survey as the one the committed manifest was written from. |
| `manifest-candidate.json` | the manifest that survey wrote. **Not valid as it stands** (see DR Congo) and not reviewed: a starting point for the re-pin once the decisions below are made. |
| `compare.md`, `compare.csv` | `boundary_manifest.py compare`: every HDX entry's pinned (old) member against the current one. |

Reproduce (needs network for the survey; the compare is offline from the survey's cache):

    python -I scripts/boundaries/boundary_manifest.py --manifest <copy of the manifest> survey \
        --cache-dir <empty dir outside the repo> --write-manifest --iso-3166-2 <iso_3166-2.json at 1880312d> \
        --out-csv <dir>/survey.csv --out-md <dir>/survey.md
    git show 553e860:api/internal/boundaries/manifest.json > old/manifest.json   # likewise survey.csv, survey-names.csv
    python -I scripts/boundaries/boundary_manifest.py --manifest <dir>/manifest-candidate.json compare \
        --old-manifest old/manifest.json --old-survey old/survey.csv --old-names old/survey-names.csv \
        --old-geometry-dir <NG.geojson, GH.geojson> --new-survey <dir>/survey.csv --new-names <dir>/survey-names.csv \
        --cache-dir <the survey's cache> --out-csv <dir>/compare.csv --out-md <dir>/compare.md

The old NG and GH geometry came from a local PostGIS volume of 2026-11-26 whose `boundary_sources`
records the pinned checksums (`e6fe0153…` NG, `3ad6d140…` GH): the `admin_boundaries` ADM1 rows,
after the loader's `ST_MakeValid`/`ST_Multi`, exported as GeoJSON. Every other old file is gone from
HDX (the old resource ids answer 404) and from local caches, so its old side is what the 2026-11-29
survey recorded.

## Findings

**Simplification (measured for NG and GH, estimated for the rest).**

- NG and GH are not simplified: NG 39,147 -> 51,973 vertices (1.33x), GH 23,669 -> 191,690 (8.1x).
  GH shares no vertex with its old file (a redrawn source); NG shares 46%.
- Where the old geometry is gone, old vertices are **estimated** as old member bytes / 40.6 bytes per
  vertex (the mean of NG's 42.4 and GH's 38.9). The new files are uniform: median 34.6 bytes per
  vertex at 15 decimals, BF 22.4 at 6 decimals, so a byte drop is not explained by precision alone
  except for BF. On that estimate:
  - **strong** (under half the old vertices): **CV** 344,854 -> 42,971 (0.13), **EH** 32,140 -> 2,796
    (0.09, now 0.58 vertices per km of boundary), **MW** 225,318 -> 34,009 (0.15);
  - **some** (50-90%): MG 0.66, SN 0.58, SS 0.62, ST 0.53, UG 0.75, ZA 0.72, ZM 0.83, ZW 0.71;
  - none for the other 33 (many grew: AO 5.8x, GA, BJ, CG, TD, MA...).
  A drop can also be a coarser *source* rather than a simplification of the same lines; only the
  old files could tell them apart, and they are gone.

**Countries the loader could no longer load as they stand.**

- **DR Congo (CD):** the zip is now 333,495,819 bytes (it was 25,462,633), over the 128 MiB cap, so
  the survey fell back to a geoBoundaries outline, and kept `enabled: true`, which validation refuses
  (outlines must be disabled). Re-pinning as generated would stop ingesting CD.
- **Burundi (BI):** the zip is now 149,946,857 bytes (was 185,552,912), still over the cap: it stays an
  outline (P11; task 4.6 would unblock it).

**Content and naming changes that would change stored labels.**

- P-codes: every file now uses dotted ISO3 codes (`NG001` -> `NGA.001`, `GH01` -> `GHA.001`); the old
  code is kept as `adm1_srcid`. `admin_boundaries.adm_pcode` would change for every unit.
- Unit counts: AO 18 -> 21, DZ 48 -> 58, EG 27 -> 28, KE 47 -> 48, SD 19 -> 20, SS 10 -> 12. Disputed
  areas are now their own units, some in two files: Hala'ib Triangle in EG and SD, Abyei in SD and
  SS, Ilemi Triangle in KE and SS (KE's north edge moves from 5.41 to 5.02°N).
- Names: Cameroon's units are now French ("Extrême-Nord", "Nord-Ouest"...); Egypt's transliterations
  changed ("Behera" -> "Beheira", "Sharkia" -> "Sharqia"...) and **two new misspellings** ("North
  Sinia", "South Sinia"); MA, SD, SL, TD renames are in `compare.csv`.
- Extents: Morocco's west edge moves from -11.78 to -13.17° at its southern limit (still stops at
  27.662°N); the full list is in `compare.csv`.
- Vintages: several went backwards (BJ 2025-10-30 -> 2023-06-01, CG 2025-10-30 -> 2017-07-06).
- Licences: unchanged (cc-by-igo for every HDX entry).

**Name overrides.** HDX fixed two of the four spelling errors: DZ "Bordj Bou Arrer" (now "Bordj Bou
Arreridj") and ZA "Nothern Cape" (now "Northern Cape"); the candidate drops those overrides. CG
"Point-Noire" and GH "Northern East" are unchanged, so their overrides stay. The new misspellings in
EG would need overrides of their own.

**geoBoundaries outlines.** All 8 links (BI, BW, DJ, LS, MU, RW, SC, TZ) still resolve and their files
match `member_sha256`: the commit-pinned snapshot links do not need resolving at load time. All 7
countries deferred as shapefile-only (BWA, DJI, LSO, MUS, RWA, SYC, TZA) now publish GeoJSON on HDX.

## Decisions (maintainer, 2026-12-10; proposal P15 to P18)

1. **P15:** accept the files as published. "Full resolution" means as the source publishes it;
   VigilAfrica never simplifies. The vertex figures above are measured for NG and GH and estimated
   for the rest; tasks 5.9 and 5.10 measure the effect at borders.
2. **P16:** build task 4.6 (stream the archive to a temporary file on disk, 512 MiB cap; only the
   ADM1 member in memory). DR Congo stays enabled `adm1`; Burundi moves from outline to `adm1`.
3. **P17:** accept the dotted P-codes, Cameroon's French names and the disputed-area units. Egypt's
   misspellings get overrides; the DZ and ZA overrides go; CG and GH keep theirs. An event in an area
   two files hold gets one label whatever the load order (migration 000022: smallest area, then
   lowest country code, then name).
4. **P18:** BW, DJ, LS, MU, RW, SC and TZ move to HDX `adm1` named states (LS and MU from ODbL to CC
   BY-IGO), so no geoBoundaries entry remains.

The re-pin's own evidence is in task 2.7 of `openspec/changes/feature-continental-coverage/tasks.md`.

## For the next re-pin

- **The disputed-areas notice** on the Data sources page (`DISPUTED_AREAS_NOTICE` in
  `web/src/data/dataSources.ts`, decision P20) states what this re-pin's files hold: Abyei, Hala'ib and
  Ilemi each as an identical polygon in two countries' files, labelled by the alphabetical tie-break.
  `web/src/data/dataSources.test.ts` checks it against the bench's `overlaps.tsv`
  (`scripts/bench-boundary-load/results-2026-12-10-limited-mirror/`). A new re-pin re-runs the bench,
  commits its results, points that test at them and fixes the notice if the overlaps changed.
- **Stated sources, not only licences** (P21): HDX labels every COD-AB file CC BY-IGO, but Algeria's now
  states "Source: OpenStreetMap" (it was "UNHCR (from GAUL)"), so its credit adds OpenStreetMap's and
  the ODbL. The credit code keys on the stated source, so another OSM-sourced file gets it too; other
  sources whose own terms may matter (GADM for EH, GQ and ST; GAUL for CG and TG) are listed for the
  maintainer in task 2.7 and not decided here. `compare.csv`'s `attribution_changed` column flags
  every entry whose attribution changed.
