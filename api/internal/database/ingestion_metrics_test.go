//go:build integration

package database_test

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"vigilafrica/api/internal/database"
	"vigilafrica/api/internal/models"
)

const (
	migration000020Up   = "../../db/migrations/000020_ingestion_run_metrics.up.sql"
	migration000020Down = "../../db/migrations/000020_ingestion_run_metrics.down.sql"
)

// TestRecordIngestionRunMetrics: a country run records its request counts and
// the scheduler run it belonged to (migration 000020, feature-continental-
// coverage task 5.11), and a run id that matches no row is an error.
func TestRecordIngestionRunMetrics(t *testing.T) {
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, testDSN)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer conn.Close(ctx)
	t.Cleanup(func() { _, _ = conn.Exec(ctx, `DELETE FROM ingestion_runs WHERE country_code = 'XM'`) })

	rec, ok := testRepo.(database.IngestionRunMetricsRecorder)
	if !ok {
		t.Fatal("the repository does not record run metrics")
	}
	id, err := testRepo.CreateIngestionRun(ctx, time.Now(), "XM")
	if err != nil {
		t.Fatal(err)
	}
	if err := testRepo.CompleteIngestionRun(ctx, id, models.RunStatusSuccess, 3, 2, nil); err != nil {
		t.Fatal(err)
	}
	batch := time.Date(2026, 11, 30, 10, 0, 0, 0, time.UTC)
	if err := rec.RecordIngestionRunMetrics(ctx, id, models.IngestionRunMetrics{SchedulerRunStartedAt: batch, EONETRequests: 2, GDACSRequests: 7}); err != nil {
		t.Fatalf("record metrics: %v", err)
	}
	var eonet, gdacs int
	var got time.Time
	if err := conn.QueryRow(ctx, `SELECT eonet_requests, gdacs_requests, scheduler_run_started_at FROM ingestion_runs WHERE id = $1`, id).
		Scan(&eonet, &gdacs, &got); err != nil {
		t.Fatal(err)
	}
	if eonet != 2 || gdacs != 7 || !got.Equal(batch) {
		t.Errorf("stored eonet=%d gdacs=%d batch=%v; want 2, 7, %v", eonet, gdacs, got, batch)
	}
	if err := rec.RecordIngestionRunMetrics(ctx, id+1_000_000, models.IngestionRunMetrics{SchedulerRunStartedAt: batch}); err == nil {
		t.Error("recording metrics for a run that does not exist succeeded")
	}
	if _, err := conn.Exec(ctx, `UPDATE ingestion_runs SET gdacs_requests = -1 WHERE id = $1`, id); err == nil {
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
