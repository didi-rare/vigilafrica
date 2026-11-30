package main

import (
	"context"
	"log"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"vigilafrica/api/internal/boundaries"
	"vigilafrica/api/internal/database"
	"vigilafrica/api/internal/ingestor"
)

// runTimeout bounds one manual run. The scheduler's run can spend up to the
// boundary loader's budget (BOUNDARY_RUN_BUDGET, at most 30 minutes, plus one
// entry) before ingesting, and ingestion at 46 countries is bounded by the
// per-country caps; 90 minutes covers both with margin.
const runTimeout = 90 * time.Minute

// cmd/ingest runs ONE scheduler run (feature-continental-coverage task 5.2):
// the same function the API's scheduler runs on every tick, so it takes the
// scheduler lease (it does nothing while the API's scheduler holds it), loads
// boundaries when BOUNDARY_LOADER_ENABLED allows, ingests the manifest's
// loaded countries with the same pause, lease renewal, rotation and
// per-country GDACS budget, and records request counts on each run row. It
// sends no alert emails.
func main() {
	ctx, cancel := context.WithTimeout(context.Background(), runTimeout)
	defer cancel()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-sigCh
		log.Println("Received termination signal, shutting down ingestor...")
		cancel()
	}()

	// Database URL from environment — required, no fallback (matches cmd/server behaviour)
	dbURL := os.Getenv("DATABASE_URL")
	if dbURL == "" {
		log.Fatal("DATABASE_URL is not set")
	}

	manifest, err := boundaries.Embedded()
	if err != nil {
		log.Fatalf("boundary manifest is invalid: %v", err)
	}

	repo, err := database.NewRepository(ctx, dbURL)
	if err != nil {
		log.Fatalf("Failed to initialize database repository: %v", err)
	}
	defer repo.Close()

	adm1Lister, ok := repo.(boundaries.ADM1Lister)
	if !ok {
		log.Fatal("repository cannot list the countries with loaded boundaries")
	}
	var boundaryLoader ingestor.BoundaryLoader
	boundaryLog := slog.Default().With("component", "boundaries")
	if enabled, cfg := boundaries.ConfigFromEnv(os.Getenv, ingestor.SchedulerLockTTL, boundaryLog); enabled {
		boundaryRepo, ok := repo.(database.BoundaryRepository)
		if !ok {
			log.Fatal("repository does not support boundary loading")
		}
		boundaryLoader = boundaries.NewLoader(manifest, boundaryRepo, nil, cfg, boundaryLog)
	}

	countries := ingestor.NewManifestCountries(boundaries.NewCoverage(manifest, adm1Lister))
	cfg := ingestor.RunConfig{CountryPause: ingestor.CountryPauseFromEnv(os.Getenv), RotationSlot: time.Hour}
	log.Printf("Starting VigilAfrica NASA EONET Ingestor — one scheduler run (pause %s between countries)", cfg.CountryPause)

	report := ingestor.RunOnce(ctx, repo, nil, boundaryLoader, countries, cfg)
	if !report.Ran {
		log.Println("Nothing ingested: another instance holds the scheduler lease, or the boundary step stopped the run")
		return
	}

	var totalFetched, totalStored, failed int
	for _, c := range report.Countries {
		if c.Err != nil {
			failed++
			log.Printf("%s: failed: %v", c.Code, c.Err)
			continue
		}
		log.Printf("%s: fetched=%d stored=%d eonet_requests=%d gdacs_requests=%d",
			c.Code, c.Result.EventsFetched, c.Result.EventsStored, c.Result.EONETRequests, c.Result.GDACSRequests)
		totalFetched += c.Result.EventsFetched
		totalStored += c.Result.EventsStored
	}
	if report.Stopped != "" {
		log.Printf("Run stopped early: %s", report.Stopped)
	}
	log.Printf("Ingestion run complete. Countries: %d (failed %d). Total fetched: %d, stored: %d",
		len(report.Countries), failed, totalFetched, totalStored)
}
