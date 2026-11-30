//go:build integration

package database_test

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"vigilafrica/api/internal/models"
)

const (
	migration000020Up   = "../../db/migrations/000020_ingestion_run_metrics.up.sql"
	migration000020Down = "../../db/migrations/000020_ingestion_run_metrics.down.sql"
	migration000021Up   = "../../db/migrations/000021_ingestion_runs_latest_index.up.sql"
	migration000021Down = "../../db/migrations/000021_ingestion_runs_latest_index.down.sql"
)

// TestCompleteIngestionRunRecordsItsMetrics: the completion writes the
// outcome, the request counts and the scheduler run in ONE statement
// (migration 000020, feature-continental-coverage task 5.11; review of the
// continental ingestion PR), so no completed run lacks its measurement. A run
// id that matches no row is an error, and a negative count is refused.
func TestCompleteIngestionRunRecordsItsMetrics(t *testing.T) {
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, testDSN)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer conn.Close(ctx)
	t.Cleanup(func() { _, _ = conn.Exec(ctx, `DELETE FROM ingestion_runs WHERE country_code = 'XM'`) })

	id, err := testRepo.CreateIngestionRun(ctx, time.Now(), "XM")
	if err != nil {
		t.Fatal(err)
	}
	batch := time.Date(2026, 11, 30, 10, 0, 0, 0, time.UTC)
	if err := testRepo.CompleteIngestionRun(ctx, id, models.IngestionRunCompletion{
		Status: models.RunStatusSuccess, EventsFetched: 3, EventsStored: 2,
		Metrics: models.IngestionRunMetrics{SchedulerRunStartedAt: batch, EONETRequests: 2, GDACSRequests: 7},
	}); err != nil {
		t.Fatal(err)
	}
	var status string
	var fetched, stored, eonet, gdacs int
	var got time.Time
	if err := conn.QueryRow(ctx, `SELECT status, events_fetched, events_stored, eonet_requests, gdacs_requests, scheduler_run_started_at
		FROM ingestion_runs WHERE id = $1`, id).Scan(&status, &fetched, &stored, &eonet, &gdacs, &got); err != nil {
		t.Fatal(err)
	}
	if status != "success" || fetched != 3 || stored != 2 || eonet != 2 || gdacs != 7 || !got.Equal(batch) {
		t.Errorf("stored %s fetched=%d stored=%d eonet=%d gdacs=%d batch=%v; want success, 3, 2, 2, 7, %v",
			status, fetched, stored, eonet, gdacs, got, batch)
	}

	// A completion outside a scheduler run records no batch, not year 1.
	solo, err := testRepo.CreateIngestionRun(ctx, time.Now(), "XM")
	if err != nil {
		t.Fatal(err)
	}
	if err := testRepo.CompleteIngestionRun(ctx, solo, models.IngestionRunCompletion{Status: models.RunStatusSuccess}); err != nil {
		t.Fatal(err)
	}
	var none *time.Time
	if err := conn.QueryRow(ctx, `SELECT scheduler_run_started_at FROM ingestion_runs WHERE id = $1`, solo).Scan(&none); err != nil {
		t.Fatal(err)
	}
	if none != nil {
		t.Errorf("a completion without a scheduler run stored batch %v, want NULL", *none)
	}

	if err := testRepo.CompleteIngestionRun(ctx, id+1_000_000, models.IngestionRunCompletion{Status: models.RunStatusSuccess}); err == nil {
		t.Error("completing a run that does not exist succeeded")
	}
	if err := testRepo.CompleteIngestionRun(ctx, id, models.IngestionRunCompletion{
		Status: models.RunStatusSuccess, Metrics: models.IngestionRunMetrics{SchedulerRunStartedAt: batch, GDACSRequests: -1},
	}); err == nil {
		t.Error("a negative request count was accepted")
	}
}

// TestMigration000020RoundTripAndReplay: down drops the three columns and the
// check, up restores them; each runs twice (§11.4).
func TestMigration000020RoundTripAndReplay(t *testing.T) {
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, testDSN)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer conn.Close(ctx)
	read := func(path string) string {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	up, down := read(migration000020Up), read(migration000020Down)
	tx, err := conn.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	columns := func() int {
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM information_schema.columns WHERE table_name = 'ingestion_runs'
			AND column_name IN ('eonet_requests', 'gdacs_requests', 'scheduler_run_started_at')`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if columns() != 3 {
		t.Fatal("precondition: 000020 is applied")
	}
	for i := 0; i < 2; i++ {
		if _, err := tx.Exec(ctx, down); err != nil {
			t.Fatalf("down (pass %d): %v", i+1, err)
		}
	}
	if columns() != 0 {
		t.Error("down left columns behind")
	}
	for i := 0; i < 2; i++ {
		if _, err := tx.Exec(ctx, up); err != nil {
			t.Fatalf("up (pass %d): %v", i+1, err)
		}
	}
	if columns() != 3 {
		t.Error("up did not restore the columns")
	}
}

// TestMigration000021RoundTripAndReplay: down drops the partial index behind
// the /health query, up restores it; each runs twice (§11.4).
func TestMigration000021RoundTripAndReplay(t *testing.T) {
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, testDSN)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer conn.Close(ctx)
	read := func(path string) string {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	up, down := read(migration000021Up), read(migration000021Down)
	tx, err := conn.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	index := func() string {
		var def string
		err := tx.QueryRow(ctx, `SELECT indexdef FROM pg_indexes
			WHERE tablename = 'ingestion_runs' AND indexname = 'idx_ingestion_runs_completed_country_started'`).Scan(&def)
		if err == pgx.ErrNoRows {
			return ""
		}
		if err != nil {
			t.Fatal(err)
		}
		return def
	}
	if def := index(); !strings.Contains(def, "(country_code, started_at DESC)") || !strings.Contains(def, "'running'") {
		t.Fatalf("precondition: 000021 is applied; index = %q", def)
	}
	for i := 0; i < 2; i++ {
		if _, err := tx.Exec(ctx, down); err != nil {
			t.Fatalf("down (pass %d): %v", i+1, err)
		}
	}
	if index() != "" {
		t.Error("down left the index behind")
	}
	for i := 0; i < 2; i++ {
		if _, err := tx.Exec(ctx, up); err != nil {
			t.Fatalf("up (pass %d): %v", i+1, err)
		}
	}
	if index() == "" {
		t.Error("up did not restore the index")
	}
}

// TestLastRunPerCountryIsTheLatestCompleted: the bounded /health query
// returns, per country, the latest COMPLETED run: never a newer 'running' row,
// and no entry for a country whose only run is still running.
func TestLastRunPerCountryIsTheLatestCompleted(t *testing.T) {
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, testDSN)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer conn.Close(ctx)
	t.Cleanup(func() { _, _ = conn.Exec(ctx, `DELETE FROM ingestion_runs WHERE country_code IN ('XK', 'XL')`) })

	base := time.Now().UTC().Add(-3 * time.Hour).Truncate(time.Second)
	run := func(country string, at time.Time, status models.IngestionRunStatus) int64 {
		id, err := testRepo.CreateIngestionRun(ctx, at, country)
		if err != nil {
			t.Fatal(err)
		}
		if status != models.RunStatusRunning {
			if err := testRepo.CompleteIngestionRun(ctx, id, models.IngestionRunCompletion{Status: status}); err != nil {
				t.Fatal(err)
			}
		}
		return id
	}
	run("XL", base, models.RunStatusSuccess)
	latest := run("XL", base.Add(time.Hour), models.RunStatusFailure)
	run("XL", base.Add(2*time.Hour), models.RunStatusRunning)
	run("XK", base.Add(time.Hour), models.RunStatusRunning)

	got, err := testRepo.GetLastIngestionRunAllCountries(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if r := got["XL"]; r == nil || r.ID != latest || r.Status != models.RunStatusFailure {
		t.Errorf("XL = %+v, want run %d (the latest completed, a failure)", r, latest)
	}
	if r, ok := got["XK"]; ok {
		t.Errorf("XK, whose only run is running, is reported: %+v", r)
	}
}
