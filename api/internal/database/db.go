package database

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"time"

	"github.com/golang-migrate/migrate/v4"
	// The migration driver is deliberately pgx, not golang-migrate's default
	// "postgres" driver. That default is built on github.com/lib/pq, which is
	// unmaintained: govulncheck reports five reachable advisories against
	// v1.10.9 (GO-2026-6166, -6168, -6170, -6171, -6172) and every one of them
	// is "Fixed in: N/A". Since the application pool already speaks pgx, this
	// import removes lib/pq from the build entirely rather than suppressing it.
	_ "github.com/golang-migrate/migrate/v4/database/pgx/v5"
	"github.com/golang-migrate/migrate/v4/source/iofs"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"vigilafrica/api/db"
	"vigilafrica/api/internal/models"
)

// Repository defines the data access methods for VigilAfrica.
type Repository interface {
	// Event methods
	UpsertEvent(ctx context.Context, e models.Event, geoJSON string) error
	// UpdateEventMetadata updates everything EXCEPT geometry on an event that
	// already exists, and reports whether a row was found. It never inserts.
	UpdateEventMetadata(ctx context.Context, e models.Event) (bool, error)
	ListEvents(ctx context.Context, filters EventFilters) ([]models.Event, int, error)
	GetEventByID(ctx context.Context, id uuid.UUID) (*models.Event, error)
	GetNearbyEvents(ctx context.Context, lat, lng float64, radiusKm float64, limit int) ([]models.Event, error)

	// Ingestion run methods (ADR-011)
	CreateIngestionRun(ctx context.Context, startedAt time.Time, countryCode string) (int64, error)
	// CompleteIngestionRun records a run's outcome, its request counts and the
	// scheduler run it belonged to in ONE statement, so a run is never recorded
	// complete without its measurement (feature-continental-coverage task
	// 5.11, migration 000020).
	CompleteIngestionRun(ctx context.Context, id int64, c models.IngestionRunCompletion) error
	GetLastIngestionRun(ctx context.Context) (*models.IngestionRun, error)
	GetLastSuccessfulIngestionRun(ctx context.Context) (*models.IngestionRun, error)
	GetFirstIngestionRun(ctx context.Context) (*models.IngestionRun, error)
	GetLastIngestionRunAllCountries(ctx context.Context) (map[string]*models.IngestionRun, error)
	// GetPreviousCompletedIngestionRun returns the latest NON-running run for a
	// country with id < beforeID, or nil. Used to deduplicate degraded alerts;
	// skipping 'running' rows matters because an orphaned one would otherwise
	// mask the streak and re-send the alert.
	GetPreviousCompletedIngestionRun(ctx context.Context, countryCode string, beforeID int64) (*models.IngestionRun, error)
	// MarkIngestionRunsAlerted records WHEN the degraded alert covering these
	// runs' streaks was delivered, in one statement, so a delivered email is
	// recorded for all its runs or none. On carry-forward the caller passes the
	// streak's original delivery time, so alert_sent_at is always a true
	// delivery time, never the time a row was merely marked.
	MarkIngestionRunsAlerted(ctx context.Context, ids []int64, deliveredAt time.Time) error

	// Enrichment + filter helpers (v0.7)
	GetEnrichmentStats(ctx context.Context) ([]EnrichmentStat, error)
	GetDistinctStatesByCountry(ctx context.Context, country string) ([]string, error)

	Close()
}

type pgRepo struct {
	pool *pgxpool.Pool
}

// NewRepository initializes a new PostgreSQL connection pool and runs migrations.
func NewRepository(ctx context.Context, databaseURL string) (Repository, error) {
	// 1. Run migrations before opening the main connection pool
	d, err := iofs.New(db.FS, "migrations")
	if err != nil {
		return nil, fmt.Errorf("failed to load migration files: %w", err)
	}

	migrateURL, err := migrateDSN(databaseURL)
	if err != nil {
		return nil, err
	}

	m, err := migrate.NewWithSourceInstance("iofs", d, migrateURL)
	if err != nil {
		return nil, fmt.Errorf("failed to initialize migrate instance: %w", err)
	}
	defer m.Close()

	if err := m.Up(); err != nil && !errors.Is(err, migrate.ErrNoChange) {
		return nil, fmt.Errorf("database migration failed: %w", err)
	}

	// 2. Initialize the application connection pool
	config, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		return nil, fmt.Errorf("failed to parse database DSN: %w", err)
	}

	// Healthy connection pool settings
	config.MaxConns = 10
	config.MinConns = 2
	config.MaxConnLifetime = time.Hour

	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		return nil, fmt.Errorf("failed to connect to database: %w", err)
	}

	// Double-check liveness (health check capability)
	if err := pool.Ping(ctx); err != nil {
		return nil, fmt.Errorf("database ping failed: %w", err)
	}

	return &pgRepo{pool: pool}, nil
}

// migrateDSN rewrites the connection URL's scheme to the one golang-migrate's
// pgx/v5 driver registers itself under ("pgx5"). Only the scheme changes; the
// credentials, host, database and query parameters are carried over untouched,
// and the application pool keeps using the original URL.
//
// The rewrite is required, not cosmetic: golang-migrate dispatches on scheme,
// so a "postgres://" URL would resolve to the lib/pq-backed driver that this
// package no longer imports, and fail at run time with an unknown-driver error
// rather than at compile time.
func migrateDSN(databaseURL string) (string, error) {
	u, err := url.Parse(databaseURL)
	if err != nil {
		return "", fmt.Errorf("failed to parse database DSN: %w", err)
	}

	switch u.Scheme {
	case "postgres", "postgresql", "pgx", "pgx5":
		u.Scheme = "pgx5"
	default:
		return "", fmt.Errorf("unsupported database URL scheme %q: expected postgres:// or postgresql://", u.Scheme)
	}

	return u.String(), nil
}

// UpsertEvent implements the idempotent UPSERT strategy for EONET events.
func (r *pgRepo) UpsertEvent(ctx context.Context, e models.Event, geoJSON string) error {
	query := `
		INSERT INTO events (
			source_id, source, title, category, status, 
			geom, geom_type, latitude, longitude, 
			event_date, source_url, raw_payload
		)
		VALUES (
			$1, $2, $3, $4, $5, 
			ST_GeomFromGeoJSON($6), $7, $8, $9, 
			$10, $11, $12
		)
		ON CONFLICT (source_id)
		DO UPDATE SET
			source      = EXCLUDED.source,
			title       = EXCLUDED.title,
			category    = EXCLUDED.category,
			status      = EXCLUDED.status,
			geom        = EXCLUDED.geom,
			geom_type   = EXCLUDED.geom_type,
			latitude    = EXCLUDED.latitude,
			longitude   = EXCLUDED.longitude,
			event_date  = EXCLUDED.event_date,
			source_url  = EXCLUDED.source_url,
			raw_payload = EXCLUDED.raw_payload,
			ingested_at = NOW();`

	_, err := r.pool.Exec(ctx, query,
		e.SourceID,
		e.Source,
		e.Title,
		e.Category,
		e.Status,
		geoJSON, // Needed for PostGIS geometry construction
		e.GeomType,
		e.Latitude,
		e.Longitude,
		e.EventDate,
		e.SourceURL,
		e.RawPayload,
	)
	if err != nil {
		return fmt.Errorf("failed to upsert event %s: %w", e.SourceID, err)
	}
	return nil
}

// UpdateEventMetadata refreshes the fields of an existing event that are
// independent of its geometry, and reports whether a row matched. It NEVER
// inserts, and never touches geom, geom_type, latitude, longitude, event_date or
// raw_payload.
//
// ⚠️ This exists because "skip the event entirely when its geometry cannot be
// verified" throws away changes that have nothing to do with geometry. Status is
// the one that matters: a flood that has since closed would stay `open` in our
// data for as long as GDACS was unreachable, which on an early-warning product
// is a worse failure than a wrong location. Title, category, dates and the raw
// payload are equally trustworthy — none of them depend on the coordinates.
//
// Geometry is deliberately excluded rather than merely unchanged: the caller
// reaches this path precisely when the incoming geometry is known-suspect, and
// the stored geometry may already have been corrected by migration 000015.
func (r *pgRepo) UpdateEventMetadata(ctx context.Context, e models.Event) (bool, error) {
	// ⚠️ event_date and raw_payload are DELIBERATELY EXCLUDED.
	//
	// Both are derived from the geometry snapshot we just refused. event_date is
	// parsed from the selected geometry's own `date` field (normalizer.go), and
	// raw_payload contains that geometry verbatim. Writing either alongside the
	// OLD geometry would produce a row asserting that an old polygon belongs to a
	// new observation — and the digest selects by event_date, so a stale extent
	// could be surfaced as a current flood.
	//
	// An earlier revision updated both, justified by the claim that "dates do not
	// depend on coordinates". That claim was false.
	query := `
		UPDATE events SET
			source      = $2,
			title       = $3,
			category    = $4,
			status      = $5,
			source_url  = $6,
			ingested_at = NOW()
		WHERE source_id = $1;`

	tag, err := r.pool.Exec(ctx, query,
		e.SourceID, e.Source, e.Title, e.Category, e.Status, e.SourceURL,
	)
	if err != nil {
		return false, fmt.Errorf("failed to update metadata for event %s: %w", e.SourceID, err)
	}
	return tag.RowsAffected() > 0, nil
}

func (r *pgRepo) Close() {
	if r.pool != nil {
		r.pool.Close()
	}
}
