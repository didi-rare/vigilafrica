package database

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"vigilafrica/api/internal/models"
)

type EventFilters struct {
	Category string
	Country  string
	State    string
	Status   string
	// DateFrom / DateTo bound event_date as a half-open interval
	// [DateFrom, DateTo). Either may be nil (unbounded on that side). Added for
	// the daily flood digest (feature-daily-flood-digest); all existing callers
	// leave them nil and are unaffected.
	DateFrom *time.Time
	DateTo   *time.Time
	Limit    int
	Offset   int
}

func appendAllowedEventFilter(conditions []string, args []interface{}, argID int, column, operator string, value interface{}) ([]string, []interface{}, int) {
	conditions = append(conditions, fmt.Sprintf("%s %s $%d", column, operator, argID))
	args = append(args, value)
	return conditions, args, argID + 1
}

func buildEventFilterClause(filters EventFilters) (string, []interface{}, int) {
	var conditions []string
	var args []interface{}
	argID := 1

	if filters.Category != "" {
		conditions, args, argID = appendAllowedEventFilter(conditions, args, argID, "category", "=", filters.Category)
	}

	if filters.Country != "" {
		conditions, args, argID = appendAllowedEventFilter(conditions, args, argID, "country_name", "ILIKE", filters.Country)
	}

	if filters.State != "" {
		conditions, args, argID = appendAllowedEventFilter(conditions, args, argID, "state_name", "ILIKE", filters.State)
	}

	if filters.Status != "" {
		conditions, args, argID = appendAllowedEventFilter(conditions, args, argID, "status", "=", filters.Status)
	}

	if filters.DateFrom != nil {
		conditions, args, argID = appendAllowedEventFilter(conditions, args, argID, "event_date", ">=", *filters.DateFrom)
	}

	if filters.DateTo != nil {
		conditions, args, argID = appendAllowedEventFilter(conditions, args, argID, "event_date", "<", *filters.DateTo)
	}

	if len(conditions) == 0 {
		return "", args, argID
	}
	return "WHERE " + strings.Join(conditions, " AND "), args, argID
}

// ListEvents retrieves a paginated and filtered list of events.
// It also returns the total count of matched records for pagination.
func (r *pgRepo) ListEvents(ctx context.Context, filters EventFilters) ([]models.Event, int, error) {
	whereClause, args, argID := buildEventFilterClause(filters)

	// First query: get total count
	countQuery := fmt.Sprintf("SELECT COUNT(*) FROM events %s", whereClause)
	var total int
	err := r.pool.QueryRow(ctx, countQuery, args...).Scan(&total)
	if err != nil {
		return nil, 0, fmt.Errorf("failed to get events count: %w", err)
	}

	if total == 0 {
		return []models.Event{}, 0, nil
	}

	// Ensure sensible pagination defaults if not parsed correctly
	limit := filters.Limit
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	offset := filters.Offset
	if offset < 0 {
		offset = 0
	}

	// Add pagination parameters
	args = append(args, limit, offset)

	// Second query: fetch actual data.
	//
	// A TOTAL order (feature-events-pagination). `ingested_at` was deliberately
	// REMOVED rather than merely supplemented: `ON CONFLICT DO UPDATE SET
	// ingested_at = NOW()` (db.go) resets it on EVERY re-upsert, so a re-ingested
	// event used to jump to the top of its event_date group and a paging client
	// could see it twice or miss the row it displaced. A tiebreaker resolves ties;
	// it cannot stop a row from moving. `id` is a UUID PRIMARY KEY — unique and
	// immutable — so this is a total order, not merely a tiebreak.
	//
	// ⚠️ What this DOES and DOES NOT guarantee. It is tempting to write "ordered
	// only by columns ingestion does not rewrite"; that would be FALSE, and an
	// independent review caught it. The same ON CONFLICT clause also sets
	// `event_date = EXCLUDED.event_date`. So the guarantee is narrower:
	//
	//   ✅ Re-ingesting an unchanged event no longer reorders anything. That is
	//      the routine case — every ingestion tick re-upserts every live event —
	//      and it is what used to churn the order on every single tick.
	//   ❌ NOT exactly-once under arbitrary writes. A row still moves if its
	//      event_date is revised (a NULL date becoming known, or an upstream
	//      correction), if a genuinely new event sorts ahead of the current page,
	//      or if re-ingestion changes a FILTERED column — category, status, or
	//      the geometry behind country_name/state_name — so the row leaves or
	//      joins the filtered set ahead of the client's offset.
	//
	// Those are properties of offset pagination over a live table, not of this
	// ordering. Eliminating them needs keyset pagination or a consistent
	// snapshot, both rejected as disproportionate in the proposal.
	query := fmt.Sprintf(`
		SELECT
			id, source_id, source, title, category, status,
			geom_type, latitude, longitude, country_name, state_name,
			event_date, source_url, ingested_at, enriched_at
		FROM events
		%s
		ORDER BY event_date DESC NULLS LAST, id DESC
		LIMIT $%d OFFSET $%d
	`, whereClause, argID, argID+1)

	rows, err := r.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, 0, fmt.Errorf("failed to query events: %w", err)
	}
	defer rows.Close()

	var events []models.Event
	for rows.Next() {
		var e models.Event
		err := rows.Scan(
			&e.ID, &e.SourceID, &e.Source, &e.Title, &e.Category, &e.Status,
			&e.GeomType, &e.Latitude, &e.Longitude, &e.CountryName, &e.StateName,
			&e.EventDate, &e.SourceURL, &e.IngestedAt, &e.EnrichedAt,
		)
		if err != nil {
			return nil, 0, fmt.Errorf("failed to scan event row: %w", err)
		}
		events = append(events, e)
	}

	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("rows iteration error: %w", err)
	}

	// Always return an allocated slice, not nil per api-contract
	if events == nil {
		events = make([]models.Event, 0)
	}

	return events, total, nil
}

// GetEventByID fetches a single event by UUID.
func (r *pgRepo) GetEventByID(ctx context.Context, id uuid.UUID) (*models.Event, error) {
	query := `
		SELECT 
			id, source_id, source, title, category, status,
			geom_type, latitude, longitude, country_name, state_name,
			event_date, source_url, ingested_at, enriched_at
		FROM events 
		WHERE id = $1
	`

	var e models.Event
	err := r.pool.QueryRow(ctx, query, id).Scan(
		&e.ID, &e.SourceID, &e.Source, &e.Title, &e.Category, &e.Status,
		&e.GeomType, &e.Latitude, &e.Longitude, &e.CountryName, &e.StateName,
		&e.EventDate, &e.SourceURL, &e.IngestedAt, &e.EnrichedAt,
	)

	if err != nil {
		return nil, fmt.Errorf("failed to get event by id: %w", err)
	}

	return &e, nil
}

// GetNearbyEvents fetches events within a given radius (in kilometers) from a central coordinate.
// It uses PostGIS ST_DWithin and Geography casting to accurately calculate distance over the sphere.
func (r *pgRepo) GetNearbyEvents(ctx context.Context, lat, lng float64, radiusKm float64, limit int) ([]models.Event, error) {
	radiusMeters := radiusKm * 1000

	query := `
		SELECT 
			id, source_id, source, title, category, status,
			geom_type, latitude, longitude, country_name, state_name,
			event_date, source_url, ingested_at, enriched_at
		FROM events 
		WHERE geom IS NOT NULL
		  AND ST_DWithin(
				geom::geography, 
				ST_SetSRID(ST_MakePoint($1, $2), 4326)::geography, 
				$3
			)
		ORDER BY ST_Distance(
				geom::geography, 
				ST_SetSRID(ST_MakePoint($1, $2), 4326)::geography
			) ASC, event_date DESC
		LIMIT $4
	`

	rows, err := r.pool.Query(ctx, query, lng, lat, radiusMeters, limit)
	if err != nil {
		return nil, fmt.Errorf("failed to search nearby events: %w", err)
	}
	defer rows.Close()

	var events []models.Event
	for rows.Next() {
		var e models.Event
		err := rows.Scan(
			&e.ID, &e.SourceID, &e.Source, &e.Title, &e.Category, &e.Status,
			&e.GeomType, &e.Latitude, &e.Longitude, &e.CountryName, &e.StateName,
			&e.EventDate, &e.SourceURL, &e.IngestedAt, &e.EnrichedAt,
		)
		if err != nil {
			return nil, fmt.Errorf("failed to scan nearby event row: %w", err)
		}
		events = append(events, e)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("rows iteration error in nearby events: %w", err)
	}

	if events == nil {
		events = make([]models.Event, 0)
	}

	return events, nil
}

// ─── Ingestion Run Methods (ADR-011) ─────────────────────────────────────────

// CreateIngestionRun inserts a new run record with status=running and returns its ID.
// Called at the start of every ingestion cycle.
func (r *pgRepo) CreateIngestionRun(ctx context.Context, startedAt time.Time, countryCode string) (int64, error) {
	query := `
		INSERT INTO ingestion_runs (started_at, status, country_code)
		VALUES ($1, 'running', $2)
		RETURNING id
	`
	var id int64
	err := r.pool.QueryRow(ctx, query, startedAt, countryCode).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("failed to create ingestion run: %w", err)
	}
	return id, nil
}

// CompleteIngestionRun updates an existing run record with final status,
// counts, error, request counts and scheduler run, in one statement.
// Called at the end of every ingestion cycle (success or failure).
func (r *pgRepo) CompleteIngestionRun(ctx context.Context, id int64, c models.IngestionRunCompletion) error {
	query := `
		UPDATE ingestion_runs
		SET
			completed_at             = NOW(),
			status                   = $2,
			events_fetched           = $3,
			events_stored            = $4,
			error                    = $5,
			eonet_requests           = $6,
			gdacs_requests           = $7,
			scheduler_run_started_at = $8
		WHERE id = $1
	`
	var schedulerRun *time.Time // NULL for a run outside a scheduler run
	if t := c.Metrics.SchedulerRunStartedAt; !t.IsZero() {
		t = t.UTC()
		schedulerRun = &t
	}
	tag, err := r.pool.Exec(ctx, query, id, c.Status, c.EventsFetched, c.EventsStored, c.Error,
		c.Metrics.EONETRequests, c.Metrics.GDACSRequests, schedulerRun)
	if err != nil {
		return fmt.Errorf("failed to complete ingestion run %d: %w", id, err)
	}
	// An UPDATE that matches no row is not a completion. Without this check a
	// run whose row was never created, or was deleted underneath it, would be
	// reported as recorded (independent review, PR #280, round 4).
	if n := tag.RowsAffected(); n != 1 {
		return fmt.Errorf("failed to complete ingestion run %d: expected to update 1 row, updated %d", id, n)
	}
	return nil
}

// GetLastIngestionRun returns the most recent ingestion run record across all countries.
// Used by: staleness watchdog, failure alerter.
func (r *pgRepo) GetLastIngestionRun(ctx context.Context) (*models.IngestionRun, error) {
	query := `
		SELECT id, country_code, started_at, completed_at, status, events_fetched, events_stored, error, created_at
		FROM ingestion_runs
		-- Completed runs only (independent review, PR #280, round 3). Every
		-- scheduled run inserts a 'running' row first; reading it made /health
		-- report the in-progress run for the whole duration of each run, hiding a
		-- failed or degraded state behind 'ok' — and a crash orphan hid it forever.
		WHERE status <> 'running'
		ORDER BY started_at DESC
		LIMIT 1
	`
	var run models.IngestionRun
	err := r.pool.QueryRow(ctx, query).Scan(
		&run.ID,
		&run.CountryCode,
		&run.StartedAt,
		&run.CompletedAt,
		&run.Status,
		&run.EventsFetched,
		&run.EventsStored,
		&run.Error,
		&run.CreatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, fmt.Errorf("failed to get last ingestion run: %w", err)
	}
	return &run, nil
}

// GetLastSuccessfulIngestionRun returns the most recent successful ingestion run.
// Used by: staleness watchdog.
func (r *pgRepo) GetLastSuccessfulIngestionRun(ctx context.Context) (*models.IngestionRun, error) {
	query := `
		SELECT id, country_code, started_at, completed_at, status, events_fetched, events_stored, error, created_at
		FROM ingestion_runs
		-- degraded runs DID ingest data (fix-gdacs-degraded-run-status). Without
		-- this, a GDACS outage would also fire a FALSE staleness alert.
		WHERE status IN ('success', 'degraded')
		ORDER BY completed_at DESC NULLS LAST, started_at DESC
		LIMIT 1
	`
	var run models.IngestionRun
	err := r.pool.QueryRow(ctx, query).Scan(
		&run.ID,
		&run.CountryCode,
		&run.StartedAt,
		&run.CompletedAt,
		&run.Status,
		&run.EventsFetched,
		&run.EventsStored,
		&run.Error,
		&run.CreatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, fmt.Errorf("failed to get last successful ingestion run: %w", err)
	}
	return &run, nil
}

// GetFirstIngestionRun returns the oldest recorded ingestion run.
// Used by: staleness watchdog when the system has not had a successful run yet.
func (r *pgRepo) GetFirstIngestionRun(ctx context.Context) (*models.IngestionRun, error) {
	query := `
		SELECT id, country_code, started_at, completed_at, status, events_fetched, events_stored, error, created_at
		FROM ingestion_runs
		ORDER BY started_at ASC
		LIMIT 1
	`
	var run models.IngestionRun
	err := r.pool.QueryRow(ctx, query).Scan(
		&run.ID,
		&run.CountryCode,
		&run.StartedAt,
		&run.CompletedAt,
		&run.Status,
		&run.EventsFetched,
		&run.EventsStored,
		&run.Error,
		&run.CreatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, fmt.Errorf("failed to get first ingestion run: %w", err)
	}
	return &run, nil
}

// GetPreviousCompletedIngestionRun — see the Repository interface.
func (r *pgRepo) GetPreviousCompletedIngestionRun(ctx context.Context, countryCode string, beforeID int64) (*models.IngestionRun, error) {
	query := `
		SELECT id, country_code, started_at, completed_at, status, events_fetched, events_stored, error, created_at, alert_sent_at
		FROM ingestion_runs
		WHERE country_code = $1 AND id < $2 AND status <> 'running'
		ORDER BY id DESC
		LIMIT 1
	`
	var run models.IngestionRun
	err := r.pool.QueryRow(ctx, query, countryCode, beforeID).Scan(
		&run.ID,
		&run.CountryCode,
		&run.StartedAt,
		&run.CompletedAt,
		&run.Status,
		&run.EventsFetched,
		&run.EventsStored,
		&run.Error,
		&run.CreatedAt,
		&run.AlertSentAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("failed to query previous completed run for %s: %w", countryCode, err)
	}
	return &run, nil
}

// MarkIngestionRunsAlerted — see the Repository interface.
func (r *pgRepo) MarkIngestionRunsAlerted(ctx context.Context, ids []int64, deliveredAt time.Time) error {
	if len(ids) == 0 {
		return nil
	}
	if _, err := r.pool.Exec(ctx, `UPDATE ingestion_runs SET alert_sent_at = $2 WHERE id = ANY($1)`, ids, deliveredAt); err != nil {
		return fmt.Errorf("failed to mark %d ingestion run(s) alerted: %w", len(ids), err)
	}
	return nil
}

// GetLastIngestionRunAllCountries returns the most recent run per country.
// Used by: /health last_ingestion_by_country map, /ready, and the run's
// stale-first ordering.
//
// ⚠️ Bounded by the number of countries, not by history (feature-continental-
// coverage, review of the continental ingestion PR). The former DISTINCT ON
// read every completed run on every /health call: p99 107 ms at a year of
// hourly runs at 46 countries (scripts/bench-continental-ingest/
// health-query-year.sql). This walks idx_ingestion_runs_country_started
// (country_code, started_at DESC; migration 000007) as a loose index scan:
// one probe per distinct country to find the next code, one probe per
// country for its latest completed run; p99 1.8 ms at the same size. A
// partial index without 'running' rows measured the same and was dropped.
func (r *pgRepo) GetLastIngestionRunAllCountries(ctx context.Context) (map[string]*models.IngestionRun, error) {
	query := `
		WITH RECURSIVE codes(country_code) AS (
			(SELECT country_code FROM ingestion_runs
			 WHERE status <> 'running' -- completed runs only; see GetLastIngestionRun
			 ORDER BY country_code LIMIT 1)
			UNION ALL
			SELECT (SELECT r.country_code FROM ingestion_runs r
			        WHERE r.status <> 'running' AND r.country_code > c.country_code
			        ORDER BY r.country_code LIMIT 1)
			FROM codes c
			WHERE c.country_code IS NOT NULL
		)
		SELECT l.id, l.country_code, l.started_at, l.completed_at, l.status,
		       l.events_fetched, l.events_stored, l.error, l.created_at, l.scheduler_run_started_at
		FROM codes c
		CROSS JOIN LATERAL (
			SELECT id, country_code, started_at, completed_at, status, events_fetched, events_stored, error, created_at,
			       scheduler_run_started_at
			FROM ingestion_runs r
			WHERE r.country_code = c.country_code AND r.status <> 'running'
			ORDER BY r.started_at DESC
			LIMIT 1
		) l
		WHERE c.country_code IS NOT NULL
	`
	rows, err := r.pool.Query(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("failed to query runs by country: %w", err)
	}
	defer rows.Close()

	result := make(map[string]*models.IngestionRun)
	for rows.Next() {
		var run models.IngestionRun
		if err := rows.Scan(
			&run.ID,
			&run.CountryCode,
			&run.StartedAt,
			&run.CompletedAt,
			&run.Status,
			&run.EventsFetched,
			&run.EventsStored,
			&run.Error,
			&run.CreatedAt,
			&run.SchedulerRunStartedAt,
		); err != nil {
			return nil, fmt.Errorf("failed to scan ingestion run row: %w", err)
		}
		cp := run
		result[cp.CountryCode] = &cp
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("rows error in GetLastIngestionRunAllCountries: %w", err)
	}
	return result, nil
}

// TryRecordStalenessAlert atomically claims a staleness alert reference.
// It returns false when the same reference was already claimed, which lets
// multiple API replicas suppress duplicate watchdog emails through Postgres.
//
// Pair with ReleaseStalenessAlertClaim: if the email send fails after a
// successful claim, the caller MUST release the claim so the next tick can
// retry. See chore-post-v11-quality-sweep B1.
func (r *pgRepo) TryRecordStalenessAlert(ctx context.Context, referenceTime time.Time) (bool, error) {
	query := `
		INSERT INTO alert_dedupe (alert_kind, reference_time)
		VALUES ('staleness', $1)
		ON CONFLICT (alert_kind, reference_time) DO NOTHING
	`
	tag, err := r.pool.Exec(ctx, query, referenceTime.UTC())
	if err != nil {
		return false, fmt.Errorf("failed to record staleness alert reference: %w", err)
	}
	return tag.RowsAffected() == 1, nil
}

// ReleaseStalenessAlertClaim removes a previously-claimed dedupe row so the
// next watchdog tick can retry the send. Called by the watchdog only when
// TryRecordStalenessAlert returned true and the subsequent SendStalenessAlert
// failed — i.e. the claim existed but no email actually went out.
//
// Race-condition note: in a multi-replica deployment, only the replica that
// won the claim should call Release. The watchdog enforces this by only
// invoking Release on the same iteration where TryRecord returned true.
func (r *pgRepo) ReleaseStalenessAlertClaim(ctx context.Context, referenceTime time.Time) error {
	query := `
		DELETE FROM alert_dedupe
		WHERE alert_kind = 'staleness'
		  AND reference_time = $1
	`
	if _, err := r.pool.Exec(ctx, query, referenceTime.UTC()); err != nil {
		return fmt.Errorf("failed to release staleness alert claim: %w", err)
	}
	return nil
}

func (r *pgRepo) TryAcquireSchedulerLock(ctx context.Context, lockName, holder string, ttl time.Duration) (bool, error) {
	query := `
		INSERT INTO scheduler_locks (lock_name, holder, locked_until)
		VALUES ($1, $2, $3)
		ON CONFLICT (lock_name) DO UPDATE
		SET holder = EXCLUDED.holder,
			locked_until = EXCLUDED.locked_until,
			updated_at = NOW()
		WHERE scheduler_locks.locked_until <= NOW()
		   OR scheduler_locks.holder = EXCLUDED.holder
		RETURNING lock_name
	`
	lockedUntil := time.Now().UTC().Add(ttl)
	var acquired string
	err := r.pool.QueryRow(ctx, query, lockName, holder, lockedUntil).Scan(&acquired)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return false, nil
		}
		return false, fmt.Errorf("failed to acquire scheduler lock: %w", err)
	}
	return true, nil
}

func (r *pgRepo) ReleaseSchedulerLock(ctx context.Context, lockName, holder string) error {
	query := `
		DELETE FROM scheduler_locks
		WHERE lock_name = $1
		  AND holder = $2
	`
	if _, err := r.pool.Exec(ctx, query, lockName, holder); err != nil {
		return fmt.Errorf("failed to release scheduler lock: %w", err)
	}
	return nil
}

// EnrichmentStat holds per-country enrichment quality metrics.
type EnrichmentStat struct {
	CountryName    *string `json:"country_name"`
	TotalEvents    int     `json:"total_events"`
	EnrichedEvents int     `json:"enriched_events"`
	SuccessRatePct float64 `json:"success_rate_pct"`
}

// GetEnrichmentStats returns per-country enrichment success rates.
// Used by: GET /v1/enrichment-stats
func (r *pgRepo) GetEnrichmentStats(ctx context.Context) ([]EnrichmentStat, error) {
	query := `
		SELECT
			country_name,
			COUNT(*)                                                   AS total_events,
			COUNT(*) FILTER (WHERE state_name IS NOT NULL)             AS enriched_events,
			ROUND(
				COUNT(*) FILTER (WHERE state_name IS NOT NULL)::numeric /
				NULLIF(COUNT(*), 0) * 100, 1
			)                                                          AS success_rate_pct
		FROM events
		GROUP BY country_name
		ORDER BY country_name NULLS LAST
	`
	rows, err := r.pool.Query(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("failed to query enrichment stats: %w", err)
	}
	defer rows.Close()

	var stats []EnrichmentStat
	for rows.Next() {
		var s EnrichmentStat
		if err := rows.Scan(&s.CountryName, &s.TotalEvents, &s.EnrichedEvents, &s.SuccessRatePct); err != nil {
			return nil, fmt.Errorf("failed to scan enrichment stat row: %w", err)
		}
		stats = append(stats, s)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("rows error in GetEnrichmentStats: %w", err)
	}
	if stats == nil {
		stats = make([]EnrichmentStat, 0)
	}
	return stats, nil
}

// GetDistinctStatesByCountry returns distinct state names for a given country.
// Used by: GET /v1/states
func (r *pgRepo) GetDistinctStatesByCountry(ctx context.Context, country string) ([]string, error) {
	var query string
	var args []interface{}

	if country != "" {
		query = `
			SELECT DISTINCT state_name
			FROM events
			WHERE country_name ILIKE $1
			  AND state_name IS NOT NULL
			ORDER BY state_name
		`
		args = append(args, country)
	} else {
		query = `
			SELECT DISTINCT state_name
			FROM events
			WHERE state_name IS NOT NULL
			ORDER BY state_name
		`
	}

	rows, err := r.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("failed to query distinct states: %w", err)
	}
	defer rows.Close()

	var states []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			return nil, fmt.Errorf("failed to scan state row: %w", err)
		}
		states = append(states, s)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("rows error in GetDistinctStatesByCountry: %w", err)
	}
	if states == nil {
		states = make([]string, 0)
	}
	return states, nil
}
