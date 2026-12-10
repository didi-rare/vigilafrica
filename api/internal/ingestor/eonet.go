package ingestor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"time"

	"vigilafrica/api/internal/database"
	"vigilafrica/api/internal/models"
	"vigilafrica/api/internal/normalizer"
)

const (
	maxEONETResponseBytes        = 5 * 1024 * 1024
	maxRetryAfterSeconds         = 60
	maxEONETEventRawPayloadBytes = 256 * 1024
	// maxTransientRetries bounds retries for network errors and 5xx-non-503
	// responses (chore-eonet-retry-backoff). Distinct from the 429/503
	// retry budget which uses maxRetries (=3) inside runIngest.
	maxTransientRetries = 2
	// closedEventWindowDays bounds the days= window on the status=closed
	// request. EONET flood events close within ~48h, so 30 days is ~15x
	// margin and survives a multi-day ingestion outage without data loss.
	// Applied ONLY to the closed query — the open query is deliberately
	// unwindowed (see runIngest). See fix-eonet-closed-events-ingest.
	closedEventWindowDays = 30
)

// transientRetryDelays are the fixed waits before retry attempts 1 and 2 on
// the transient path (network errors, 5xx non-503). Indices 0 and 1 are
// consumed in order.
var transientRetryDelays = [maxTransientRetries]time.Duration{
	5 * time.Second,
	15 * time.Second,
}

// Package-level test seams below. Three vars (eonetHTTPClient, eonetURL,
// eonetSleepFn) form an implicit Ingestor surface — tests override them via
// the install* helpers in eonet_test.go. Consolidating these into an explicit
// Ingestor struct is **deferred to a follow-up PR** (chore-eonet-ingestor-struct
// or similar) — the change is larger than the rest of chore-post-v11-quality-sweep
// Phase 3 combined (touches scheduler.go, all eonet tests, and any other
// caller of Ingest), and R1 of the sweep spec explicitly authorizes splitting
// Phase 3 items into focused follow-ups when scope creep risks bloating one PR.
// See chore-post-v11-quality-sweep B6.

// eonetHTTPClient is the HTTP client used to fetch EONET events.
// Declared as a package-level var so tests can inject a transport that
// simulates network errors (which httptest.Server can't reproduce directly).
var eonetHTTPClient = &http.Client{Timeout: 30 * time.Second}

// eonetURL is the NASA EONET v3 events endpoint.
// Declared as var (not const) to allow override in tests via eonetURL = server.URL.
var eonetURL = "https://eonet.gsfc.nasa.gov/api/v3/events"

// eonetSleepFn is the sleep function used between retries.
// Replaced in tests to avoid real wall-clock waits (openspec-review §9.11).
var eonetSleepFn = func(ctx context.Context, d time.Duration) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(d):
		return nil
	}
}

// CountryConfig defines a country's ingestion parameters.
// BBox is [min_lon, min_lat, max_lon, max_lat] in WGS84 (EPSG:4326).
//
// The countries ingested come from the boundary manifest
// (api/internal/boundaries/manifest.json): enabled `adm1` entries whose ADM1
// rows are loaded (feature-continental-coverage spec §3). There is no country
// list in this package; see CountriesFromEntries and ManifestCountries.
type CountryConfig struct {
	Code string     // ISO 3166-1 alpha-2 (e.g. "NG", "GH")
	Name string     // English country name (e.g. "Nigeria", "Ghana")
	BBox [4]float64 // [min_lon, min_lat, max_lon, max_lat]
}

// The lease invariant (feature-continental-coverage tasks 5.4 and 5.5, and the
// review of the continental ingestion PR). The scheduler takes the country's
// start time, then renews its 5-minute lease, then works on the country; so
// the lease lasts until at least start + schedulerLockTTL. Everything the
// country does — creating its run row, fetching and storing, completing the
// row with its measurement, the degraded-alert lookups — runs under one
// deadline, start + countryBudget, which is 30 s short of the TTL. No country
// can outlive the lease, and no second holder can take it while a country is
// still working.
const (
	// countryBudget bounds a country's whole lifecycle.
	countryBudget = 4*time.Minute + 30*time.Second
	// countryWorkBudget bounds fetching and storing, so the last 30 s of the
	// country's budget are left for completing its run row: a country stopped
	// by it is recorded as failed, not left 'running'.
	countryWorkBudget = 4 * time.Minute
	// dbCallTimeout bounds each bookkeeping query (developers-go.md §3.5):
	// the run row, the dedupe lookups, the country list, the renewal.
	dbCallTimeout = 15 * time.Second
)

// ErrEONETUnavailable marks a fetch that failed because EONET did not give a
// usable answer after its retries (network errors, HTTP 5xx, 429 or 503, a
// body cut off): the upstream, not this country. The scheduler's circuit
// breaker counts consecutive countries that fail this way.
var ErrEONETUnavailable = errors.New("EONET unavailable")

// withinBBox reports whether (lon, lat) falls inside bbox, which is
// [min_lon, min_lat, max_lon, max_lat] in WGS84 (EPSG:4326).
//
// Bounds are inclusive, matching the semantics of EONET's own bbox query
// parameter. Longitudes may legitimately be negative (Ghana's min_lon is -3.5),
// so no sign assumptions are made.
func withinBBox(bbox [4]float64, lon, lat float64) bool {
	return lon >= bbox[0] && lon <= bbox[2] && lat >= bbox[1] && lat <= bbox[3]
}

// IngestResult holds the outcome of a single ingestion run for one country.
type IngestResult struct {
	EventsFetched int
	EventsStored  int
	// EventsSkippedBBox counts events dropped because their resolved point fell
	// outside the queried country's bounding box. Tracked separately from the
	// EventsFetched-EventsStored delta, which also absorbs normalise failures,
	// missing geometry, and upsert failures — so it cannot indicate an upstream
	// bbox leak on its own.
	EventsSkippedBBox int
	// EventsGeomResolved counts polygon events whose geometry was replaced with
	// the matching authoritative GDACS episode.
	EventsGeomResolved int

	// EventsGeomUnresolved counts polygon events SKIPPED because their geometry
	// could not be verified against GDACS.
	//
	// ⚠️ This replaces the former EventsUnverifiedGeom, and the semantics are the
	// opposite. That counter recorded events STORED without verification, on the
	// principle of not discarding data we cannot check. EONET's axis
	// transposition made that principle unsafe: unverifiable polygon geometry is
	// not merely unchecked, it is known-suspect, and storing it let one GDACS
	// outage overwrite a corrected row via the source_id upsert. Such events are
	// now skipped, so a rising value here means events are MISSING, not wrong.
	EventsGeomUnresolved int

	// EventsMetadataOnly counts events whose geometry could not be verified but
	// which already existed, so their non-geometry fields were refreshed while the
	// stored geometry was left untouched.
	EventsMetadataOnly int

	// EONETRequests and GDACSRequests count the HTTP requests actually issued
	// for this country (retries included; GDACS cache hits are not requests).
	// Recorded on the run row for the continental-ingestion measurement
	// (task 5.11, migration 000020).
	EONETRequests int
	GDACSRequests int

	// EventsGeomUpstreamFailed is the subset of EventsGeomUnresolved that failed
	// because GDACS could not ANSWER (transport, 5xx, budget, partial episode
	// scan) — as opposed to answering with no matching polygon. Any non-zero
	// value makes the run degraded (fix-gdacs-degraded-run-status).
	EventsGeomUpstreamFailed int

	// StorageErrors counts events whose database write (upsert or metadata-only
	// update) failed. Any non-zero value makes the run a FAILURE: the run did not
	// store what it fetched, and recording success — or merely degraded — over a
	// lost write is exactly the silent-loss shape this change exists to remove
	// (independent review, PR #280, round 4; before, these were only logged).
	StorageErrors int

	Run *models.IngestionRun
}

// runOutcome decides the recorded status of a finished run.
//
// ⚠️ Before fix-gdacs-degraded-run-status this was "failure if ingestErr, else
// success", so a GDACS outage that silently dropped every flood polygon still
// recorded success and kept /health green. A completed run with any upstream
// GDACS failure is now degraded. Refusals (GDACS answered, nothing matched) do
// NOT degrade a run: that is the fail-closed check working, and counting it
// would leave the system degraded forever over one unmatchable flood.
func runOutcome(result *IngestResult, ingestErr error) (models.IngestionRunStatus, *string) {
	// Precedence: a fetch/record error, then lost writes, then a GDACS outage.
	// But the MESSAGE carries every cause that applies, in that order: a run
	// that failed to fetch its second response may also have lost a write from
	// the first and hit a GDACS outage, and the operator needs all three
	// (independent review, PR #280, round 7; earlier rounds kept only the first).
	var causes []string
	if result != nil {
		if result.StorageErrors > 0 {
			causes = append(causes, fmt.Sprintf("%d event(s) could not be written to the database", result.StorageErrors))
		}
		if result.EventsGeomUpstreamFailed > 0 {
			causes = append(causes, fmt.Sprintf("GDACS returned no usable answer for %d polygon event(s)", result.EventsGeomUpstreamFailed))
		}
	}
	join := func(first string, rest []string) *string {
		msg := first
		for _, c := range rest {
			msg += "; additionally " + c
		}
		return &msg
	}
	if ingestErr != nil {
		return models.RunStatusFailure, join(ingestErr.Error(), causes)
	}
	if result != nil && result.StorageErrors > 0 {
		// Takes precedence over degraded: a lost write is a failure of THIS
		// system, not of an upstream, and must not be reported as the milder
		// condition (round 4).
		return models.RunStatusFailure, join("failure: "+causes[0], causes[1:])
	}
	if result != nil && result.EventsGeomUpstreamFailed > 0 {
		msg := fmt.Sprintf("degraded: GDACS returned no usable answer for %d polygon event(s) "+
			"(unreachable, erroring, rate-limited, or the per-country request budget exhausted); new ones were not stored "+
			"and existing ones kept their last verified geometry",
			result.EventsGeomUpstreamFailed)
		return models.RunStatusDegraded, &msg
	}
	return models.RunStatusSuccess, nil
}

// Ingest pulls events from NASA EONET for the given country, upserts them
// (F-013 deduplication), and records the run in ingestion_runs (ADR-011).
func Ingest(ctx context.Context, repo database.Repository, country CountryConfig) (*IngestResult, error) {
	return IngestWithBudget(ctx, repo, country, NewRunBudget())
}

// IngestWithBudget is Ingest with an explicit run budget.
//
// The run loops create ONE budget per run and pass it to every country: the
// budget's answer cache is per run, so an event fetched through two
// neighbours' overlapping boxes is looked up once. The request allowance and
// deadline are per country (task 5.5): this function resets them before the
// country starts, so no caller can forget to. The country's work is bounded
// by countryBudget and countryWorkBudget from now; the scheduler's run applies
// the same bounds from its own clock (runAllCountries).
func IngestWithBudget(ctx context.Context, repo database.Repository, country CountryConfig, budget *RunBudget) (*IngestResult, error) {
	now := time.Now()
	fin, cancelFin := context.WithDeadline(ctx, now.Add(countryBudget))
	defer cancelFin()
	work, cancelWork := context.WithDeadline(fin, now.Add(countryWorkBudget))
	defer cancelWork()
	return ingestCountry(fin, work, repo, country, budget, now)
}

// ingestCountry runs one country. fin bounds the whole country (its run row
// and every bookkeeping query); work, a child of fin with an earlier
// deadline, bounds fetching and storing. runStartedAt is the scheduler run
// the country belongs to, recorded with the outcome (migration 000020).
func ingestCountry(fin, work context.Context, repo database.Repository, country CountryConfig, budget *RunBudget, runStartedAt time.Time) (*IngestResult, error) {
	if budget == nil {
		budget = NewRunBudget()
	}
	budget.startCountry()
	startedAt := time.Now()

	cctx, cancelCreate := context.WithTimeout(fin, dbCallTimeout)
	runID, createErr := repo.CreateIngestionRun(cctx, startedAt, country.Code)
	cancelCreate()
	if createErr != nil {
		// Ingestion still proceeds — events are worth storing even when the
		// run cannot be recorded — but the outcome is a FAILURE: with no run
		// row, /health keeps reporting the previous run and nothing would
		// otherwise alert (independent review, PR #280, round 6; before, this
		// was only logged and the run returned success).
		slog.Error("ingestion: failed to create run record", "country", country.Code, "err", createErr)
		runID = 0
	}

	slog.Info("ingestion: run started",
		"run_id", runID,
		"country", country.Code,
		"started_at", startedAt.Format(time.RFC3339),
	)

	// Fetch and store under the work deadline; the run row below is written
	// under fin, so a country stopped at the work deadline is recorded as
	// failed instead of left 'running'.
	result, ingestErr := runIngest(work, repo, country, budget)
	if ingestErr != nil && errors.Is(context.Cause(work), context.DeadlineExceeded) {
		ingestErr = fmt.Errorf("country ingestion stopped at its time limit (%s for fetching and storing, %s in all, "+
			"under the %s scheduler lease renewed before each country): %w",
			countryWorkBudget, countryBudget, schedulerLockTTL, ingestErr)
	}
	result.GDACSRequests = budget.spentThisCountry()

	completedAt := time.Now()
	duration := completedAt.Sub(startedAt)

	if createErr != nil {
		recordErr := fmt.Errorf("run record could not be created, so this run is unrecorded: %w", createErr)
		if ingestErr == nil {
			ingestErr = recordErr
		} else {
			ingestErr = fmt.Errorf("%w; additionally %w", ingestErr, recordErr)
		}
	}

	status, errMsg := runOutcome(result, ingestErr)
	if ingestErr == nil && status == models.RunStatusFailure {
		// A failure decided from the result itself (lost database writes) must
		// propagate exactly like a fetch failure, or the scheduler would take the
		// success branch and never send the failure alert (round 4).
		ingestErr = errors.New(*errMsg)
	}

	if runID > 0 {
		dctx, cancelComplete := context.WithTimeout(fin, dbCallTimeout)
		completeErr := repo.CompleteIngestionRun(dctx, runID, models.IngestionRunCompletion{
			Status: status, EventsFetched: result.EventsFetched, EventsStored: result.EventsStored, Error: errMsg,
			Metrics: models.IngestionRunMetrics{
				SchedulerRunStartedAt: runStartedAt, EONETRequests: result.EONETRequests, GDACSRequests: result.GDACSRequests,
			},
		})
		cancelComplete()
		if completeErr != nil {
			// The outcome was computed but never recorded: the row stays
			// 'running', /health keeps reporting the previous run, and the
			// scheduler would otherwise treat this run as done. Surface it as
			// the failure it is so the failure alert fires (independent review,
			// PR #280, round 4; before, this was only logged).
			slog.Error("ingestion: failed to complete run record", "run_id", runID, "status", status, "err", completeErr)
			if ingestErr == nil {
				ingestErr = fmt.Errorf("run %d finished as %s but its record could not be updated: %w", runID, status, completeErr)
			} else {
				// Both failed: the run's own error AND the fact that it was never
				// recorded. Neither may hide the other in the alert (round 5).
				ingestErr = fmt.Errorf("%w; additionally the run record could not be updated: %w", ingestErr, completeErr)
			}
			status, errMsg = runOutcome(result, ingestErr)
		}
		result.Run = &models.IngestionRun{
			ID:            runID,
			CountryCode:   country.Code,
			StartedAt:     startedAt,
			CompletedAt:   &completedAt,
			Status:        status,
			EventsFetched: result.EventsFetched,
			EventsStored:  result.EventsStored,
			Error:         errMsg,
		}
	}

	if ingestErr != nil {
		slog.Error("ingestion: run failed",
			"run_id", runID,
			"country", country.Code,
			"duration_ms", duration.Milliseconds(),
			"events_fetched", result.EventsFetched,
			"events_stored", result.EventsStored,
			"events_skipped_bbox", result.EventsSkippedBBox,
			"events_geom_unresolved", result.EventsGeomUnresolved,
			"events_geom_resolved", result.EventsGeomResolved,
			"events_metadata_only", result.EventsMetadataOnly,
			"events_geom_upstream_failed", result.EventsGeomUpstreamFailed,
			"eonet_requests", result.EONETRequests,
			"gdacs_requests", result.GDACSRequests,
			"err", ingestErr,
		)
		return result, ingestErr
	}

	slog.Info("ingestion: run complete",
		"run_id", runID,
		"country", country.Code,
		"duration_ms", duration.Milliseconds(),
		"events_fetched", result.EventsFetched,
		"events_stored", result.EventsStored,
		"events_skipped_bbox", result.EventsSkippedBBox,
		"events_geom_unresolved", result.EventsGeomUnresolved,
		"events_geom_resolved", result.EventsGeomResolved,
		"events_metadata_only", result.EventsMetadataOnly,
		"events_geom_upstream_failed", result.EventsGeomUpstreamFailed,
		"eonet_requests", result.EONETRequests,
		"gdacs_requests", result.GDACSRequests,
	)
	return result, nil
}

// runIngest is the core fetch-normalise-upsert loop for a single country.
//
// EONET is queried TWICE per country and the results unioned:
//
//  1. status=open  — deliberately WITHOUT a days window
//  2. status=closed&days=30
//
// This is not arbitrary. EONET accepts only open|closed|all for status; the
// previous single request used the invalid value "open,closed", which EONET
// silently degraded to open-only. Because every EONET flood event closes
// within ~48h, floods were never ingested at all (fix-eonet-closed-events-ingest).
//
// The obvious repair — status=all&days=N — regresses wildfires: they stay open
// for months (the oldest open Nigeria wildfire is dated 2024-10-24), and days
// filters on event date, so any practical window drops them. EONET cannot
// express "open OR closed-within-N-days" in one request, hence two.
//
// Overlap between the two responses is harmless: UpsertEvent is idempotent on
// source_id (F-013).
func runIngest(ctx context.Context, repo database.Repository, country CountryConfig, budget *RunBudget) (*IngestResult, error) {
	result := &IngestResult{}

	bbox := fmt.Sprintf("%.4f,%.4f,%.4f,%.4f",
		country.BBox[0], country.BBox[1],
		country.BBox[2], country.BBox[3],
	)

	if budget == nil {
		budget = NewRunBudget()
	}

	// No days window on the open query — long-burning wildfires must not be dropped.
	openURL := fmt.Sprintf("%s?bbox=%s&category=floods,wildfires&status=open", eonetURL, bbox)
	closedURL := fmt.Sprintf("%s?bbox=%s&category=floods,wildfires&status=closed&days=%d",
		eonetURL, bbox, closedEventWindowDays)

	for _, reqURL := range []string{openURL, closedURL} {
		// §3.6 — abort between requests rather than issuing the second one
		// against an already-cancelled context.
		if err := ctx.Err(); err != nil {
			return result, err
		}
		body, err := fetchEONET(ctx, reqURL, country.Code, &result.EONETRequests)
		if err != nil {
			return result, err
		}
		if err := processEONETBody(ctx, repo, country, body, result, budget); err != nil {
			return result, err
		}
	}

	return result, nil
}

// fetchEONET performs a single EONET request with the full retry budget:
// 2 transient retries (5s/15s) for network errors and 5xx-non-503, and a
// 3-retry 429/503 budget honouring the server's retry_after hint.
//
// requests, when non-nil, is incremented for every HTTP request issued.
func fetchEONET(ctx context.Context, reqURL string, countryCode string, requests *int) ([]byte, error) {
	slog.Info("ingestion: fetching from EONET", "country", countryCode, "url", reqURL)

	var body []byte
	var reqErr error
	var resp *http.Response
	maxRetries := 3
	transientAttempt := 0 // counts retries on the transient path (network errors, 5xx non-503)

	for attempt := 0; attempt <= maxRetries; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
		if err != nil {
			return nil, fmt.Errorf("failed to create http request: %w", err)
		}
		req.Header.Set("Accept", "application/json")
		req.Header.Set("User-Agent", "VigilAfrica-Ingestor")

		if requests != nil {
			*requests++
		}
		resp, reqErr = eonetHTTPClient.Do(req)
		if reqErr != nil && ctx.Err() != nil {
			// Our own deadline or shutdown, not EONET: no retry, and not counted
			// by the run's EONET circuit breaker.
			return nil, fmt.Errorf("EONET request stopped: %w", reqErr)
		}
		if reqErr != nil {
			// Network error (TCP stall, connection reset, DNS, request timeout).
			// Retry up to maxTransientRetries with fixed 5s/15s delays.
			if transientAttempt >= maxTransientRetries {
				return nil, fmt.Errorf("%w: http request failed after %d retries: %w", ErrEONETUnavailable, maxTransientRetries, reqErr)
			}
			sleepDuration := transientRetryDelays[transientAttempt]
			slog.Warn("ingestion: transient error, retrying",
				"country", countryCode,
				"cause", "network-error",
				"attempt", transientAttempt+1,
				"sleep_sec", int(sleepDuration.Seconds()),
				"err", reqErr,
			)
			transientAttempt++
			if err := eonetSleepFn(ctx, sleepDuration); err != nil {
				return nil, err
			}
			continue
		}

		if resp.StatusCode == http.StatusOK {
			body, reqErr = readLimitedResponseBody(resp.Body, maxEONETResponseBytes)
			resp.Body.Close()
			if reqErr != nil {
				return nil, fmt.Errorf("%w: failed to read response body: %w", ErrEONETUnavailable, reqErr)
			}
			break
		}

		if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == http.StatusServiceUnavailable {
			// best-effort: a read error here just yields empty bytes, which
			// fall through to the exponential-backoff branch below (§4.7).
			bodyBytes, _ := readLimitedResponseBody(resp.Body, 64*1024) //nolint:errcheck
			resp.Body.Close()

			if attempt == maxRetries {
				// The outer loop runs attempts 0..maxRetries inclusive, so reaching this
				// branch means we already tried maxRetries+1 times. Report that honestly.
				return nil, fmt.Errorf("%w: unexpected EONET status after %d attempts: %d", ErrEONETUnavailable, maxRetries+1, resp.StatusCode)
			}

			var rateLimitData struct {
				RetryAfter int `json:"retry_after"`
			}

			// Exponential fallback: 5s, 10s, 20s if retry_after is absent or unparseable.
			sleepSeconds := 5 * (1 << attempt)
			if err := json.Unmarshal(bodyBytes, &rateLimitData); err == nil && rateLimitData.RetryAfter > 0 {
				if rateLimitData.RetryAfter > maxRetryAfterSeconds {
					return nil, fmt.Errorf("%w: EONET retry_after %d exceeds maximum %d seconds", ErrEONETUnavailable, rateLimitData.RetryAfter, maxRetryAfterSeconds)
				}
				// Dynamic backoff: honour the server's hint + 5s buffer for clock drift.
				sleepSeconds = rateLimitData.RetryAfter + 5
			}

			slog.Warn("ingestion: high demand, retrying",
				"country", countryCode,
				"status", resp.StatusCode,
				"attempt", attempt+1,
				"sleep_sec", sleepSeconds,
			)

			if err := eonetSleepFn(ctx, time.Duration(sleepSeconds)*time.Second); err != nil {
				return nil, err
			}
			continue
		}

		// 5xx other than 503 — transient server error, retry with the same
		// 2-retry / 5s,15s budget as network errors.
		if resp.StatusCode >= 500 && resp.StatusCode < 600 {
			resp.Body.Close()
			if transientAttempt >= maxTransientRetries {
				return nil, fmt.Errorf("%w: unexpected EONET status %d after %d transient retries", ErrEONETUnavailable, resp.StatusCode, maxTransientRetries)
			}
			sleepDuration := transientRetryDelays[transientAttempt]
			slog.Warn("ingestion: transient error, retrying",
				"country", countryCode,
				"cause", "server-error-5xx",
				"status", resp.StatusCode,
				"attempt", transientAttempt+1,
				"sleep_sec", int(sleepDuration.Seconds()),
			)
			transientAttempt++
			if err := eonetSleepFn(ctx, sleepDuration); err != nil {
				return nil, err
			}
			continue
		}

		// 4xx (non-429) and any other unexpected status — no retry.
		resp.Body.Close()
		return nil, fmt.Errorf("unexpected EONET status: %d", resp.StatusCode)
	}

	return body, nil
}

// processEONETBody decodes one EONET response and normalises + upserts each
// event into repo, accumulating counts into result. Called once per request in
// the open/closed union, so both counters sum across the two responses.
//
// The two result sets are disjoint in practice — an event is either open or
// closed, never both (verified against the live Nigeria bbox: 27 open, 1
// closed, empty intersection). The only overlap window is an event closing
// upstream between the two requests, in which case UpsertEvent's idempotency
// on source_id (F-013) still stores it once, though EventsFetched would count
// it twice. Treat EventsFetched as "records seen upstream", not a distinct count.
func processEONETBody(
	ctx context.Context,
	repo database.Repository,
	country CountryConfig,
	body []byte,
	result *IngestResult,
	gdacsBudget *RunBudget,
) error {
	var root struct {
		Events []normalizer.RawEONETEvent `json:"events"`
	}
	if err := json.Unmarshal(body, &root); err != nil {
		return fmt.Errorf("failed to decode EONET JSON: %w", err)
	}

	result.EventsFetched += len(root.Events)
	slog.Info("ingestion: events fetched", "country", country.Code, "count", len(root.Events))

	for _, rawEvt := range root.Events {
		rawEvtBytes, _ := json.Marshal(rawEvt)
		if len(rawEvtBytes) > maxEONETEventRawPayloadBytes {
			return fmt.Errorf("EONET event %s raw payload exceeds maximum %d bytes", rawEvt.ID, maxEONETEventRawPayloadBytes)
		}

		event, geoJSON, err := normalizer.Normalize(rawEvt, rawEvtBytes)
		if err != nil {
			slog.Warn("ingestion: normalize failed", "country", country.Code, "source_id", rawEvt.ID, "err", err)
			continue
		}
		if geoJSON == "" {
			slog.Warn("ingestion: skipping event with no geometry", "country", country.Code, "source_id", event.SourceID)
			continue
		}

		// Cancellation check inside the event loop (§3.6). Resolution below is
		// network-bound and this loop now has non-trivial per-event cost.
		if ctx.Err() != nil {
			return ctx.Err()
		}

		// Polygon geometry from EONET is NOT trustworthy: EONET republishes GDACS
		// polygons with latitude and longitude reversed, which stored a Cameroonian
		// flood inside Kwara State. Resolve the authoritative geometry from GDACS,
		// matching the episode by vertex count, and SKIP the event if that cannot
		// be done (fix-eonet-polygon-transposition).
		//
		// ⚠️ Skipping, not storing-and-flagging, is what makes this fail closed.
		// The upsert is keyed on source_id, so storing an unresolved event would
		// let a single GDACS outage overwrite a previously corrected row with the
		// transposed polygon again — silently, while the run reported success.
		// Nothing is written unless the geometry is verified.
		//
		// ⚠️ The polygon is preserved, not reduced to its centroid. GetNearbyEvents
		// runs ST_DWithin against geom, which for a polygon measures to the nearest
		// edge; collapsing a flood to a point would drop it for users inside the
		// flood but far from its centre. The centroid is stored separately in
		// lat/lon so the map, which skips null-coordinate events, can render it.
		if event.Longitude == nil && event.Latitude == nil {
			positions := polygonPositionsFromGeoJSON(geoJSON)
			if len(positions) == 0 {
				slog.Warn("ingestion: skipping event with unusable polygon geometry",
					"country", country.Code, "source_id", event.SourceID)
				result.EventsGeomUnresolved++
				continue
			}

			source := ""
			if event.SourceURL != nil {
				source = *event.SourceURL
			}

			resolved, failure := gdacsBudget.resolveTyped(ctx, source, positions)
			if failure != resolveOK {
				result.EventsGeomUnresolved++
				if failure == resolveUpstream {
					result.EventsGeomUpstreamFailed++
				}

				// ⚠️ Do NOT drop the whole event. Its geometry is suspect; its
				// title, status, category and dates are not, and they do not depend
				// on the coordinates. Discarding them would leave an existing row
				// stale — most damagingly, a flood that has since CLOSED would stay
				// `open` in our data for as long as GDACS was unreachable, which on
				// an early-warning product is worse than a wrong location.
				//
				// Geometry is deliberately excluded from this update: the stored
				// geometry may already have been corrected (migration 000015), and
				// the incoming geometry is exactly what we distrust.
				mctx, cancelMeta := context.WithTimeout(ctx, dbCallTimeout) // §3.5
				updated, err := repo.UpdateEventMetadata(mctx, event)
				cancelMeta()
				if err != nil {
					slog.Error("ingestion: metadata-only update failed",
						"country", country.Code, "source_id", event.SourceID, "err", err)
					result.StorageErrors++
					continue
				}
				if updated {
					result.EventsMetadataOnly++
					slog.Warn("ingestion: geometry unverified; updated metadata and KEPT existing geometry",
						"country", country.Code,
						"source_id", event.SourceID,
						"vertices", len(positions),
					)
				} else {
					// A new event we cannot place. Inserting it with unverified
					// geometry is what this whole change forbids, so it is skipped —
					// and counted, because that is coverage we are missing.
					slog.Warn("ingestion: skipping NEW event whose geometry could not be verified",
						"country", country.Code,
						"source_id", event.SourceID,
						"vertices", len(positions),
					)
				}
				continue
			}

			geoJSON = resolved.GeoJSON
			positions = polygonPositionsFromGeoJSON(geoJSON)
			// The stored geometry is GDACS's polygon, so geom_type must say so —
			// it previously kept whatever EONET declared, which could disagree with
			// what was actually written and with the OpenAPI enum.
			polygon := "Polygon"
			event.GeomType = &polygon
			event.Longitude = &resolved.Lon
			event.Latitude = &resolved.Lat
			result.EventsGeomResolved++
			slog.Info("ingestion: replaced EONET polygon with the matching GDACS episode",
				"country", country.Code,
				"source_id", event.SourceID,
				"episode", resolved.EpisodeID,
				"vertices", resolved.Vertices,
			)

			// Containment for a polygon is an INTERSECTION test, not a centroid
			// test. A flood straddling the border legitimately belongs to this
			// country even when its centroid sits outside the box.
			if !envelopesOverlap(country.BBox, positionsBBox(positions)) {
				slog.Warn("ingestion: skipping polygon event outside country bbox",
					"country", country.Code, "source_id", event.SourceID)
				result.EventsSkippedBBox++
				continue
			}
		} else {
			// Containment guard: EONET's server-side bbox filter is a hint, not a
			// guarantee — it has been observed returning events wholly outside the
			// requested box (a Florida wildfire against the Nigeria bbox). Validate
			// client-side so foreign events never reach the database.
			if !withinBBox(country.BBox, *event.Longitude, *event.Latitude) {
				slog.Warn("ingestion: skipping event outside country bbox",
					"country", country.Code,
					"source_id", event.SourceID,
					"lon", *event.Longitude,
					"lat", *event.Latitude,
				)
				result.EventsSkippedBBox++
				continue
			}
		}

		// F-013: upsert on source_id — idempotent, no duplicates. Each write
		// has its own bound (§3.5), so one stalled statement cannot spend the
		// country's whole work budget.
		uctx, cancelUpsert := context.WithTimeout(ctx, dbCallTimeout)
		err = repo.UpsertEvent(uctx, event, geoJSON)
		cancelUpsert()
		if err != nil {
			slog.Error("ingestion: upsert failed", "country", country.Code, "source_id", event.SourceID, "err", err)
			result.StorageErrors++
			continue
		}
		result.EventsStored++
	}

	return nil
}

func readLimitedResponseBody(r io.Reader, maxBytes int64) ([]byte, error) {
	limited := io.LimitReader(r, maxBytes+1)
	body, err := io.ReadAll(limited)
	if err != nil {
		return nil, err
	}
	if int64(len(body)) > maxBytes {
		return nil, fmt.Errorf("response body exceeds maximum %d bytes", maxBytes)
	}
	return body, nil
}
