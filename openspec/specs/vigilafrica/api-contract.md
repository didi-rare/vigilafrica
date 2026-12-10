# VigilAfrica — API Contract Specification

**Version**: 1.0
**Status**: LOCKED — Approved 2026-04-12
**Maintained by**: @didi-rare

> **Governance rule**: All API changes (new endpoints, new query params, schema changes, behaviour changes) must update this document FIRST. Any implementation that diverges from this contract is drift and will be caught by OpenSpec validation. Agents must not add endpoints or fields not defined here.

---

## 1. Global Conventions

### Base URLs

| Environment | URL                                  |
|-------------|--------------------------------------|
| Local dev   | `http://localhost:8080`              |
| Staging     | `https://api-staging.vigilafrica.org` |
| Production  | `https://api.vigilafrica.org`        |

### Content Type

- All requests with a body: `Content-Type: application/json`
- All responses: `Content-Type: application/json`

### Error Response Format

All error responses use the same shape, regardless of status code:

```json
{
  "error": "<human-readable error description>"
}
```

Stack traces, internal error messages, database errors, and file paths are **never** exposed in API responses.

### Timestamp Format

All timestamps are ISO 8601 in UTC: `2026-04-12T13:00:00Z`

### UUID Format

All IDs are UUID v4: `550e8400-e29b-41d4-a716-446655440000`

### Pagination

Paginated endpoints use query params `?limit=<n>&offset=<n>`.

| Param    | Default | Min | Max | Description              |
|----------|---------|-----|-----|--------------------------|
| `limit`  | 50      | 1   | 200 | Results per page         |
| `offset` | 0       | 0   | —   | Number of results to skip |

Paginated responses always include a `meta` block:

```json
{
  "data": [...],
  "meta": {
    "total": 142,
    "limit": 50,
    "offset": 0
  }
}
```

### CORS

CORS is enabled and the allowed `Origin` is set via the `CORS_ORIGIN` environment variable. In production this is the Vercel deployment domain. In local dev, `CORS_ORIGIN=*` is acceptable.

### Null Handling

- Fields that may be absent use `null` in the JSON response — fields are **never omitted** from the response shape
- Array fields are always `[]` (empty array) when empty — never `null`
- Two documented exceptions, both on `GET /health`: `last_ingestion_by_country` is omitted when there are no completed runs or the database is unreachable (an empty map carries no information), and a run record's `country_code` is omitted when empty. Both are marked optional in the OpenAPI schema and the TypeScript type. `last_ingestion` follows the rule and is `null` in those cases; the six other run-record keys are always present.

---

## 2. Endpoint: GET /health

**Feature**: F-001
**Milestone**: v0.1
**Auth**: None

### Description

Returns the health status of the API service and ingestion telemetry. It must still respond `200` when the database is unavailable — it is the liveness probe the container healthcheck uses — in which case `last_ingestion` is `null` and `last_ingestion_by_country` is omitted (see Null Handling above). Deployment smoke tests gate on `GET /ready`, which answers `503` only when every ingested country's last run failed or the database is unreadable, and `200` otherwise, so a `degraded` service status never blocks a deploy.

> **Updated 2026-10-03 (`fix-gdacs-degraded-run-status`).** This section described the v0.1 shape until then; `last_ingestion`, `last_ingestion_by_country` and the `degraded` status have existed since v0.5 (ADR-011). `openspec/specs/vigilafrica/openapi.yaml` holds the full schema.

### Request

```
GET /health
```

No query parameters. No request body.

### Response: 200 OK

```json
{
  "status": "ok",
  "version": "1.6.1",
  "last_ingestion": {
    "country_code": "NG",
    "status": "success",
    "started_at": null,
    "completed_at": "2026-10-03T10:00:41Z",
    "events_fetched": null,
    "events_stored": null,
    "error": null
  },
  "last_ingestion_by_country": {
    "NG": {
      "country_code": "NG",
      "status": "success",
      "started_at": null,
      "completed_at": "2026-10-03T10:00:41Z",
      "events_fetched": null,
      "events_stored": null,
      "error": null
    }
  },
  "boundaries": {
    "loaded": 2,
    "failed": [],
    "not_ingested": [],
    "manifest_sha256": "<64 hex characters>"
  }
}
```

Every key of a run record except `country_code` (omitted when empty) is always present. On the public API `started_at`, `events_fetched`,
`events_stored` and `error` are **redacted to `null`** (`runToResponse` in
`api/internal/handlers/health.go`; nothing in the server enables the unredacted form today), so
only `status`, `completed_at` and `country_code` carry values. `status` is never `null`.

Before the first completed run, the same request returns `{"status": "ok", "version": "1.6.1", "last_ingestion": null, "boundaries": {...}}`; when the database is unreachable, `boundaries` is `null` too.

| Field     | Type   | Description                                         |
|-----------|--------|-----------------------------------------------------|
| `status`  | string | `"ok"`, or `"degraded"` when any **ingested** country's last ingestion run was `failure` or `degraded` (ingested: an enabled manifest country whose boundaries are loaded; a country no longer ingested is ignored) |
| `version` | string | Semantic version, injected at build time via ldflags |
| `last_ingestion` | object\|null | Always present. Most recent **completed** run across all countries (in-progress runs are never reported); `null` before the first completed run or when the database is unreachable. Reported for compatibility: it decides neither `status` nor readiness |
| `last_ingestion_by_country` | object | Most recent **completed** run per country code, for every country that has ever run (a country no longer ingested stays listed). **Omitted** when empty or when the database is unreachable. At 46 countries it holds up to 46 entries of the shape above |
| `last_ingestion.status` | string | `success`, `failure`, `degraded` (`running` stays in the enum but is never reported) — never `null` |
| `last_ingestion.completed_at` | string\|null | RFC 3339; the only timestamp exposed publicly |
| `last_ingestion.started_at`, `events_fetched`, `events_stored`, `error` | null | Always `null` on the public API (redacted); keys are present so the shape is stable |
| `boundaries` | object\|null | Always present. The boundary loader's state (`feature-continental-coverage`); `null` when it cannot be read |
| `boundaries.loaded` | integer | Manifest countries whose boundaries are loaded and whose stored events were re-named against them |
| `boundaries.failed` | string[] | Alpha-2 codes of manifest countries whose **current** manifest entry failed its last load attempt (for example a checksum mismatch); `[]` when none. A country can be loaded on an earlier entry and failed on the current one |
| `boundaries.not_ingested` | string[] | Alpha-2 codes of enabled manifest countries with named states whose boundaries are **not loaded**, so they are neither ingested nor offered until they load (`feature-continental-coverage` spec §3); `[]` when none. A country that failed and never loaded is in both `failed` and `not_ingested` |
| `boundaries.manifest_sha256` | string | SHA-256 of the canonicalised boundary manifest compiled into the server |
| `boundaries.temp_dir_error` | string | **Only when** the loader's last run found its temp directory (`BOUNDARY_TMP_DIR`) missing, not a directory or not writable: which directory, why, and the fix. No country is downloaded until it is fixed; ingestion goes on with the boundaries already stored (`feature-continental-coverage` task 4.6) |

Run `status` is one of `running`, `success`, `failure`, `degraded`. **`degraded`**: the run completed, but GDACS returned no usable answer for at least one flood polygon (unreachable, erroring, rate-limited, or the per-country request budget ran out); new flood areas among them were not stored and existing ones kept their last verified outline. It counts as a completed run for staleness alerting; `failure` does not.

**`GET /ready`** uses the same body but returns **`503`** only when the last run of **every** ingested country is `failure`, or the database cannot be queried (decision P2, `feature-continental-coverage`, 2026-11-25; until then one failed country was enough). One country's failure shows as `status: "degraded"` and does not fail readiness. The rule is evaluated over the countries ingested now: a country no longer ingested is ignored, and a country that has never run does not count as failed, so a fresh database is ready. A `degraded` run does **not** make `/ready` fail: an upstream data provider being down does not stop this API serving. Nor does a country in `boundaries.failed` or `boundaries.not_ingested`.

### Performance Contract

Response time: **< 100ms** (p99)

The per-country query (`GetLastIngestionRunAllCountries`, run by `/health` and `/ready` on every call) is bounded by the number of countries, not by the run history: a loose index scan over the existing `idx_ingestion_runs_country_started` (`country_code, started_at DESC`, migration `000007`). At a year of hourly runs at 46 countries (402,960 rows), 500 executions took p50 1.1 ms and p99 1.8 ms server side; the `DISTINCT ON` it replaced took p50 89 ms and p99 107 ms, over the whole budget on its own. A partial index without `running` rows measured the same p99, so none was added (`scripts/bench-continental-ingest/health-query-year.sql`, `results-2026-11-30-local/health-query-year-000021.txt`; feature-continental-coverage, review of the continental ingestion PR).

---

## 3. Endpoint: GET /v1/events

**Feature**: F-006
**Milestone**: v0.3
**Auth**: None

### Description

Returns a paginated list of enriched natural events. Supports filtering by category, state, and status.

### Request

```
GET /v1/events[?country=<name>|country_code=<iso>][&category=<value>][&state=<value>][&status=<value>][&limit=<n>][&offset=<n>]
```

### Query Parameters

| Param          | Type    | Allowed Values            | Default | Description                                       |
|----------------|---------|---------------------------|---------|---------------------------------------------------|
| `country`      | string  | `Nigeria`, `Ghana`        | — (all) | Filter by country name (case-insensitive)         |
| `country_code` | string  | `NG`, `GH`                | — (all) | Filter by ISO 3166-1 alpha-2 code (case-insens.)  |
| `category`     | string  | `floods`, `wildfires`     | — (all) | Filter by event category                          |
| `state`        | string  | Any enriched state name   | — (all) | Filter by state name (case-insensitive)           |
| `status`       | string  | `open`, `closed`          | `open`  | Filter by event status                            |
| `limit`        | integer | 1–200                     | 50      | Maximum results per page                          |
| `offset`       | integer | ≥ 0                       | 0       | Pagination offset                                 |

**Country input semantics:**

- `country` and `country_code` are interchangeable inputs for the same filter — pass one or the other.
- If both are supplied, `country_code` wins; `country` is ignored.
- Unknown values (e.g. `country=Atlantis`, `country_code=XX`) return HTTP 400 with `{"error":"unknown country: supported values are NG, GH (or Nigeria, Ghana)"}`.
- Omit both to return the unfiltered list.

### Response: 200 OK

```json
{
  "data": [
    {
      "id": "550e8400-e29b-41d4-a716-446655440000",
      "source_id": "EONET_5678",
      "source": "eonet",
      "title": "Flooding in Benue State",
      "category": "floods",
      "status": "open",
      "geometry_type": "Point",
      "latitude": 7.33,
      "longitude": 8.13,
      "country_name": "Nigeria",
      "state_name": "Benue",
      "event_date": "2026-04-10T00:00:00Z",
      "ingested_at": "2026-04-12T08:00:00Z"
    }
  ],
  "meta": {
    "total": 1,
    "limit": 50,
    "offset": 0
  }
}
```

### EventSummary Schema

| Field           | Type            | Nullable | Description                                              |
|-----------------|-----------------|----------|----------------------------------------------------------|
| `id`            | UUID string     | No       | Internal VigilAfrica event UUID                          |
| `source_id`     | string          | No       | Original EONET event ID (e.g., `EONET_5678`)            |
| `source`        | string          | No       | Data source — always `"eonet"` in MVP                   |
| `title`         | string          | No       | Human-readable event title from EONET                   |
| `category`      | string          | No       | `"floods"` or `"wildfires"`                             |
| `status`        | string          | No       | `"open"` or `"closed"`                                  |
| `geometry_type` | string          | Yes      | `"Point"` or `"Polygon"`. `null` if no geometry         |
| `latitude`      | number          | Yes      | Centroid latitude. `null` for non-Point or no geometry  |
| `longitude`     | number          | Yes      | Centroid longitude. `null` for non-Point or no geometry |
| `country_name`  | string          | Yes      | `"Nigeria"` or `null` if not yet enriched               |
| `state_name`    | string          | Yes      | Nigerian state name or `null` if outside Nigeria        |
| `event_date`    | ISO 8601 string | Yes      | Original event timestamp from EONET                     |
| `ingested_at`   | ISO 8601 string | No       | When VigilAfrica ingested this event                    |

### Response: 400 Bad Request

Returned for invalid query parameter values:

```json
{
  "error": "invalid category: 'earthquake'. valid values: floods, wildfires"
}
```

```json
{
  "error": "invalid limit: must be between 1 and 200"
}
```

### Empty Result

```json
{
  "data": [],
  "meta": {
    "total": 0,
    "limit": 50,
    "offset": 0
  }
}
```

The `data` field is **always an array**, never `null`.

---

## 4. Endpoint: GET /v1/events/:id

**Feature**: F-007
**Milestone**: v0.3
**Auth**: None

### Description

Returns the full detail of a single event by its internal UUID.

### Request

```
GET /v1/events/:id
```

| Path Param | Type        | Description              |
|------------|-------------|--------------------------|
| `id`       | UUID string | Internal VigilAfrica UUID |

### Response: 200 OK

```json
{
  "id": "550e8400-e29b-41d4-a716-446655440000",
  "source_id": "EONET_5678",
  "source": "eonet",
  "title": "Flooding in Benue State",
  "category": "floods",
  "status": "open",
  "geometry_type": "Point",
  "latitude": 7.33,
  "longitude": 8.13,
  "country_name": "Nigeria",
  "state_name": "Benue",
  "event_date": "2026-04-10T00:00:00Z",
  "ingested_at": "2026-04-12T08:00:00Z",
  "enriched_at": "2026-04-12T08:01:00Z",
  "source_url": "https://eonet.gsfc.nasa.gov/api/v3/events/EONET_5678"
}
```

### EventDetail Schema

All fields from EventSummary (§3), plus:

| Field        | Type            | Nullable | Description                                      |
|--------------|-----------------|----------|--------------------------------------------------|
| `enriched_at` | ISO 8601 string | Yes      | When spatial enrichment was run. `null` if not yet enriched |
| `source_url`  | string          | Yes      | Direct link to the original EONET event page     |

### Response: 404 Not Found

```json
{
  "error": "event not found"
}
```

### Response: 400 Bad Request

```json
{
  "error": "invalid event id: must be a valid UUID"
}
```

---

## 5. Endpoint: GET /v1/context

**Feature**: F-008
**Milestone**: v0.4
**Auth**: None

### Description

Returns the caller's detected location (via MaxMind GeoLite2 local file — no external API call) and a list of open events in their resolved country and state. Enables the "What is happening near me?" experience.

### Request

```
GET /v1/context
```

No query parameters. No request body. Caller IP is read from:
1. `X-Forwarded-For` header (first IP — from Vercel proxy)
2. Fallback: `RemoteAddr` from the HTTP request

### Response: 200 OK — Location Resolved

```json
{
  "location": {
    "country_code": "NG",
    "country_name": "Nigeria",
    "state_name": "Benue"
  },
  "events": [
    {
      "id": "550e8400-e29b-41d4-a716-446655440000",
      "title": "Flooding in Benue State",
      "category": "floods",
      "status": "open",
      "state_name": "Benue",
      "country_name": "Nigeria",
      "event_date": "2026-04-10T00:00:00Z"
    }
  ]
}
```

### ContextLocation Schema

| Field          | Type   | Description                                   |
|----------------|--------|-----------------------------------------------|
| `country_code` | string | ISO 3166-1 alpha-2 country code (e.g., `"NG"`) |
| `country_name` | string | English country name (e.g., `"Nigeria"`)       |
| `state_name`   | string | English state/subdivision name. May be `null` if only country resolved |

### ContextEvent Schema (simplified EventSummary)

| Field          | Type            | Description                    |
|----------------|-----------------|--------------------------------|
| `id`           | UUID string     | Internal event UUID             |
| `title`        | string          | Event title                     |
| `category`     | string          | `"floods"` or `"wildfires"`   |
| `status`       | string          | `"open"` or `"closed"`        |
| `state_name`   | string \| null  | Nigerian state name             |
| `country_name` | string \| null  | Country name                    |
| `event_date`   | ISO 8601 string | Event timestamp                 |

### Response: 200 OK — Location Not Resolved

```json
{
  "location": null,
  "events": []
}
```

> **Critical behaviour**: This endpoint **always returns HTTP 200**. Location resolution failure is a graceful degradation, not an error. A `4xx` or `5xx` response must never be returned for a failed IP lookup.

### Performance Contract

Response time: **< 200ms** (p99). The GeoIP lookup is a local file read — no network calls permitted.

---

## 6. Endpoint: GET /v1/digest/today.json

Returns the day's flood events grouped by country → state — the same content as
the daily digest email (`feature-daily-flood-digest`).

```
GET /v1/digest/today.json
```

- **Scope:** `category = floods` whose `event_date` falls on the current **UTC**
  calendar day (`[00:00, 24:00) UTC`). Events without an `event_date` are excluded.
- **Grouping:** country → state, both sorted alphabetically; missing
  country/state names group under `"Unknown"`.

### Response (200)

```json
{
  "date": "2026-06-02",
  "generated_at": "2026-06-02T06:00:03Z",
  "total": 1,
  "by_country": [
    {
      "country_name": "Nigeria",
      "states": [
        {
          "state_name": "Benue",
          "events": [
            {
              "id": "f35c6f52-beeb-4b47-8133-99d27a2adb98",
              "title": "Flooding in Makurdi",
              "event_date": "2026-06-02T04:11:00Z",
              "source_url": "https://eonet.gsfc.nasa.gov/..."
            }
          ]
        }
      ]
    }
  ]
}
```

> **Critical behaviour**: An empty day **always returns HTTP 200** with
> `total: 0` and `"by_country": []` — never a 404 or 500. `by_country`
> serializes as `[]`, not `null`.

---

## 7. HTTP Status Code Reference

| Code | Meaning              | When Used                                               |
|------|----------------------|---------------------------------------------------------|
| 200  | OK                   | Successful response (including empty results)           |
| 400  | Bad Request          | Invalid query param value, non-UUID path param          |
| 404  | Not Found            | Event ID does not exist in the database                 |
| 405  | Method Not Allowed   | Wrong HTTP method (e.g., POST to a GET endpoint)        |
| 500  | Internal Server Error| Unrecoverable error (database down, panic recovered)    |

### 500 Response

```json
{
  "error": "internal server error"
}
```

Stack traces and internal details are **never** included in the 500 response.

---

## 8. Environment Variables

All configuration is via environment variables. No hardcoded values in source code.

| Variable                  | Required | Default                     | Description                                                     |
|---------------------------|----------|-----------------------------|-----------------------------------------------------------------|
| `DATABASE_URL`            | Yes      | —                           | PostgreSQL DSN: `postgres://user:pass@host:5432/dbname`         |
| `GEOIP_DB_PATH`           | Yes      | `/data/GeoLite2-City.mmdb`  | Absolute path to MaxMind GeoLite2-City `.mmdb` file             |
| `API_PORT`                | No       | `8080`                      | HTTP server port                                                |
| `CORS_ORIGIN`             | No       | `*`                         | Allowed CORS origin (set to Vercel domain in production)        |
| `INGEST_INTERVAL_MINUTES` | No       | `60`                        | Polling interval for scheduled ingestion (F-012)                |
| `RATE_LIMIT_RPM`          | No       | `60`                        | API rate limit in requests per minute (v0.5+)                   |
| `LOG_LEVEL`               | No       | `info`                      | Structured log level: `debug`, `info`, `warn`, `error`          |
| `APP_VERSION`             | No       | `dev`                       | Injected at build time via `-ldflags "-X main.version=0.1.0"`  |
| `VITE_API_BASE_URL`       | No       | `http://localhost:8080`     | Frontend env var — API base URL for `fetch()` calls            |
