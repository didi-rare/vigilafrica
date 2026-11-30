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

// runMargin is added to the longest a run can last, for the lease, the
// country list and the alerts. The timeout itself is derived in main from the
// boundary loader's budget (BOUNDARY_RUN_BUDGET plus the entry in flight) and
// the ingestion budget (INGEST_RUN_BUDGET plus the country in flight): about
// 25 + 55 + 5 = 85 minutes at the defaults.
const runMargin = 5 * time.Minute

// cmd/ingest runs ONE scheduler run (feature-continental-coverage task 5.2):
// the same function the API's scheduler runs on every tick, so it takes the
// scheduler lease (it does nothing while the API's scheduler holds it), loads
// boundaries when BOUNDARY_LOADER_ENABLED allows, ingests the manifest's
// loaded countries with the same pause, lease renewal, rotation and
// per-country GDACS budget, and records request counts on each run row. It
// sends no alert emails.
func main() {
	manifest, err := boundaries.Embedded()
	if err != nil {
		log.Fatalf("boundary manifest is invalid: %v", err)
	}
	boundaryLog := slog.Default().With("component", "boundaries")
	loaderEnabled, loaderCfg := boundaries.ConfigFromEnv(os.Getenv, ingestor.SchedulerLockTTL, boundaryLog)
	runCfg := ingestor.RunConfigFromEnv(os.Getenv, time.Hour, slog.Default().With("component", "ingest"))
	runTimeout := runCfg.MaxDuration() + runMargin
	if loaderEnabled {
		runTimeout += loaderCfg.MaxRunDuration()
	}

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
	if loaderEnabled {
		boundaryRepo, ok := repo.(database.BoundaryRepository)
		if !ok {
			log.Fatal("repository does not support boundary loading")
		}
		boundaryLoader = boundaries.NewLoader(manifest, boundaryRepo, nil, loaderCfg, boundaryLog)
	}

	countries := ingestor.NewManifestCountries(boundaries.NewCoverage(manifest, adm1Lister))
	log.Printf("Starting VigilAfrica NASA EONET Ingestor — one scheduler run (pause %s between countries, timeout %s)",
		runCfg.CountryPause, runTimeout)

	report := ingestor.RunOnce(ctx, repo, nil, boundaryLoader, countries, runCfg)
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
		log.Printf("Run stopped early: %s; not reached: %v", report.Stopped, report.NotReached)
	}
	log.Printf("Ingestion run complete. Countries: %d (failed %d). Total fetched: %d, stored: %d",
		len(report.Countries), failed, totalFetched, totalStored)
}
