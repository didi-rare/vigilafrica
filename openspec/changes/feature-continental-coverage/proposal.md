# Change: Continental Coverage, First Release (feature-continental-coverage)

**Status:** Proposed (33/63 tasks: decisions, two reviews, the manifest and loader PR's tasks 2.2–2.5, 3.1–3.6 and 3.8, the countries PR's tasks 2.1, 4.1, 4.4 and 4.5, and the continental ingestion PR's tasks 5.1–5.8 and 5.12; the staging halves of 4.2 and 4.3 follow the countries PR's merge, task 5.11's 24-hour run follows promotion, and 5.9 and 5.10 wait on gap handling). Phase 1 of [`feature-place-first-direction`](../../proposals/feature-place-first-direction.md).
**Scoping record:** [`openspec/proposals/feature-continental-coverage.md`](../../proposals/feature-continental-coverage.md) holds the measurements, the HDX survey and the two blocking decisions. This change record turns them into buildable work.

## Why

VigilAfrica names events in two countries. ADR-017 (2026-11-19) makes the product continental, and the scoping proposal measured why it matters: roughly twelve times as many African floods are in the feed as in Nigeria and Ghana, and floods continue somewhere on the continent in every month on record. Continental coverage is what changes what a visitor sees, so it is built before the validation gate (Phase 2 of the direction).

## What changes

1. **One checked-in country manifest becomes the only list of covered countries.** Today the list exists four times: `DefaultCountries` in the ingester, `countryCodeToName` in the API, `SUPPORTED_COUNTRIES`/`COUNTRY_CENTERS` in the web app, and enums in the OpenAPI contract. All four are replaced by the manifest (decided 2026-11-19: Decision 1, a seed loader driven by a checked-in manifest with checksums).
2. **A boundary loader** downloads each country's HDX COD-AB zip, which holds every admin level, extracts the ADM1 file, refuses it if its checksum differs, and in one transaction replaces the country's boundaries, re-names its stored events and records source and vintage. A country whose manifest entry is unchanged is skipped, so a deploy downloads nothing unless the manifest changed. The loader runs at the start of every scheduler run, so a start that finds the lock held only delays it by one tick.
3. **Ingestion polls one box per country, paced** (decided 2026-11-19: Decision 2), with the scheduler lease renewed between countries and the GDACS budget made per country and sized from measurement.
4. **Per-country failure stops being whole-service failure.** `/ready` currently answers 503 when any one country's last run failed; at 46 countries one feed hiccup would fail the deploy gate. Alerts become at most two emails per run (failed, degraded) instead of one per country.
5. **Every stored event is named by a country.** The 8 countries without named states in this release (7 shapefile-only, and Burundi) get country outlines, and events whose geometry touches no covered country are no longer stored. An enabled country whose boundaries have never loaded is not ingested until they load.
6. **The API and web app become continental:** `/v1/countries`, a searchable country picker, a state picker that waits for a country, a continental default map view, visible boundary provenance, and hazard-neutral copy. `/v1/states` stops accepting a missing country one release after the web change, because the web app and the API deploy separately.

## Scope

- **First release: the countries whose HDX COD-AB boundaries are published as GeoJSON and fit the loader's 128 MiB archive cap, South Africa included.** South Africa's 89 MB is its whole zip; its ADM1 file is 20 MB. Built 2026-11-29 (`scripts/boundaries/survey.md`): 47 states publish GeoJSON (the scoping record counted 45; Gabon and Madagascar have since added it), and **46** are enabled with named states, Gabon and Madagascar included (P8). Burundi publishes GeoJSON, but its 186 MB zip is over the cap, so it is an outline until task 4.6 (P11). Western Sahara, which has its own COD-AB file, is a disabled entry: its events are named, and it is neither ingested nor offered (P10).
- **Deferred to the shapefile tranche for named states:** the 7 shapefile-only countries (BWA, DJI, LSO, MUS, RWA, SYC, TZA). They get country outlines in this release. Madagascar was deferred on 2026-11-19 as shapefile-only; that no longer holds, and it gets named states (P8).
- Boundaries load at full resolution; no simplification (scoping proposal, open question 2).

## Decisions

Made by the maintainer, each as recommended.

| # | Question | Decision |
|---|---|---|
| P1 | Where does the loader run? | 2026-11-25: inside the API, in the scheduler's startup goroutine before the first ingestion, under the existing `scheduler_locks` lease, with an off-switch for demo, dev and CI. Boot never waits on HDX; no host change. Amended 2026-11-26 after the second review: it runs at the start of every locked run, not only at startup, because a startup run that finds the lease held is skipped. |
| P2 | When does `/ready` answer 503? | 2026-11-25: only when every country's last run failed, or a run query failed. A single country's failure shows as `degraded` in `/health`. |
| P3 | South Africa in the first release? | 2026-11-25, revised the same day after review: yes. Its ADM1 file is 20 MB, not 89 MB. |
| P4 | The legacy `api/cmd/seed` binary? | 2026-11-25: delete it. It loads simplified Nigeria under the code `NGA`; stored rows use `NG`. |
| P5 | Boxes for Nigeria and Ghana | 2026-11-25: use the same rule as every country (file extent plus 0.1°). Nigeria's box narrows by about half a degree on the west; that strip is outside Nigeria's file, so events there are fetched through the neighbours' boxes. |
| P6 | Events outside every covered country | 2026-11-25: load country outlines for the 9 deferred countries, and stop storing events that match no African country. This also drops events in territory no file covers (Western Sahara), points at sea and slivers between states; each is counted before the cleanup. (Corrected 2026-11-29: Western Sahara has its own COD-AB file and is loaded as a disabled entry, so its events are named; the territories no file covers are listed in `scripts/boundaries/survey.md`. The outlines are now for 8 countries: the 7 still shapefile-only and Burundi, see P8 and P11.) |
| P7 | A source file that no longer matches its checksum | 2026-11-25: fail that country loudly and fix it by updating the manifest after review. No self-hosted mirror. |
| P8 | Gabon and Madagascar, which now publish GeoJSON on HDX | 2026-11-29: named states (`adm1`, enabled) from HDX COD-AB, like every other GeoJSON country. This replaces the 2026-11-19 deferral of Madagascar, which rested on its being shapefile-only. |
| P9 | Licences and attribution of the boundary sources | 2026-11-29: attribute everything. Every manifest entry carries `license` (one of `cc-by-igo`, `cc-by-4.0`, `odbl-1.0`, `public-domain`, `cc-by-sa-3.0`) and `attribution`; validation refuses an entry without either or with an unknown id, and `boundary_sources` records both (migration `000018`). The web app credits every source: a boundary credit in the map's attribution control, and the full notices in a Data sources section of the partner page, linked from the footer. Open for legal review, not blocking: whether ODbL's share-alike reaches event names derived from an ODbL outline (Lesotho and Mauritius). |
| P10 | Western Sahara | 2026-11-29: stays a disabled entry. Its boundaries name events there; it is neither ingested nor offered. |
| P11 | Burundi, whose 186 MB zip is over the 128 MiB cap | 2026-11-29: stays an outline; the cap is not raised. Named states wait for a loader that reads one zip member without holding the whole archive in memory (task 4.6). |
| P12 | Ghana's "Northern East" → "North East" override, which reloads GH | 2026-11-29: keep it. |
| P14 | HDX changes its download links on every refresh (amends P7) | 2026-12-10: resolve the link, pin the content. The download link is resolved from the HDX dataset and resource name at load time; the member checksum pins the content; a content change still fails loudly and is fixed by re-pinning after review. Each HDX entry names `hdx_dataset` and `hdx_resource` instead of `archive_url`; geoBoundaries outlines keep their content-addressed snapshot link. Why: HDX refreshed the COD-AB datasets on 2026-11-23 and 2026-12-08, each refresh gives the zip a new resource id, and the id is part of the link, so after 2026-12-08 all 47 pinned `data.humdata.org` links answered 404. |
| P13 | API memory | 2026-11-29: the API container gets a 1 GiB hard limit with no swap and `GOMEMLIMIT=768MiB`, in both the staging and production compose files. The host (maintainer's figures, 2026-11-29) has 3,814 MB, 2,444 MB available and no swap, and staging and production share it, so an unbounded API could push the kernel's OOM killer onto Postgres. A crash-loop guard backs off a country whose previous attempt did not finish (spec §2). |

## Not in this change

- The near-me panel and the 30-day display window (Phase 3 of the direction).
- New hazard categories (D3), changes to the digest's content or shape (D4), simplification, ADM2.
- Named states for the 7 shapefile-only countries, and for Burundi until task 4.6.

## Risks

- **HDX availability and refreshes.** Boot does not depend on HDX (P1), unchanged countries are skipped, and checksums are taken on the extracted ADM1 file so a refresh of other levels does not break loading. HDX refreshes give every zip a new download link, so the loader resolves the link at load time (P14); a changed ADM1 file still fails loudly (P7), and a fresh database cannot load that country until the manifest is re-pinned after review, and does not ingest it meanwhile. A failed country is retried once a day (an HDX API or download outage after an hour).
- **GDACS budget at 46 countries.** One per-run deadline would starve late countries; the budget becomes per country, and the share of degraded runs over 24 hours is an acceptance criterion.
- **Memory on a shared host with no swap.** A country's archive is held in memory while it loads. The API is capped at 1 GiB with `GOMEMLIMIT=768MiB` (P13), measured under that limit by the committed bench, and an OOM kill mid-country makes that country back off for `BOUNDARY_RETRY_HOURS` instead of crash-looping.
- **Licence terms.** Every source is credited (P9). Whether ODbL's share-alike reaches event names derived from an ODbL outline is open for legal review; it does not block this release.
- **The lease.** A long country load could outlive the 5-minute lease. Each load transaction has a statement timeout under the TTL, and a failed renewal stops the run.
- **Deploy order.** The web app (Vercel) and the API (SSH) deploy separately, so `/v1/states` changes in two steps (spec §4).
- **Events changing country.** The smallest-area match now competes across borders from different sources. The before/after script runs again after all countries load and every change is explained.
- **Source name errors.** HDX names contain mistakes (South Africa's "Nothern Cape"); the manifest carries name overrides and the spot check uses ISO 3166-2 names, an independent source.
- **The digest widens.** It has no country filter, so it covers every covered country with no code change. That follows D4 (the endpoint is left alone); the partner page says so.
- **Stale-open wildfires multiply.** The list is newest first so they sink; the display window arrives in Phase 3. Their count on the first page is recorded after release.
