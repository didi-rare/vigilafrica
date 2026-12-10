package main

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"vigilafrica/api/internal/alert"
	"vigilafrica/api/internal/boundaries"
	"vigilafrica/api/internal/database"
	"vigilafrica/api/internal/digest"
	"vigilafrica/api/internal/geoip"
	"vigilafrica/api/internal/handlers"
	"vigilafrica/api/internal/ingestor"
)

// version is injected at build time via:
// go build -ldflags "-X main.version=1.1.1" ./cmd/server/
//
// The source-level fallback should match the most recent shipped release so
// that an accidentally ldflag-less build doesn't silently report a wildly
// stale version. Bump alongside each tagged release.
var version = "1.1.1"

func main() {
	// ── Structured JSON logging ───────────────────────────────────────────────
	logLevel := slog.LevelInfo
	if os.Getenv("LOG_LEVEL") == "debug" {
		logLevel = slog.LevelDebug
	}
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: logLevel})))

	// ── Shutdown context (SIGTERM / SIGINT) ───────────────────────────────────
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()

	// ── Database ──────────────────────────────────────────────────────────────
	dbURL := os.Getenv("DATABASE_URL")
	if dbURL == "" {
		slog.Error("DATABASE_URL is not set")
		os.Exit(1)
	}

	repo, err := database.NewRepository(ctx, dbURL)
	if err != nil {
		slog.Error("database initialization failed", "err", err)
		os.Exit(1)
	}
	defer repo.Close()

	// ── GeoIP ─────────────────────────────────────────────────────────────────
	var geoReader *geoip.Reader
	geoIPPath := os.Getenv("GEOIP_DB_PATH")
	if geoIPPath == "" {
		geoIPPath = "/usr/share/GeoIP/GeoLite2-City.mmdb"
	}
	if r, geoErr := geoip.NewReader(geoIPPath); geoErr != nil {
		slog.Warn("GeoIP reader failed — context localization will degrade gracefully", "err", geoErr)
	} else {
		geoReader = r
		defer geoReader.Close()
	}

	// ── Alert config + scheduler + watchdog ───────────────────────────────────
	alertClient := alert.NewClient(loadAlertConfigFromEnv(), slog.Default().With("component", "alert"))

	// ── Boundary manifest + loader (feature-continental-coverage §1, §2) ───────
	// The manifest is compiled in and validated by a CI test, so a parse error
	// here is a build bug: fail fast rather than serve without a country list.
	manifest, err := boundaries.Embedded()
	if err != nil {
		slog.Error("boundary manifest is invalid", "err", err)
		os.Exit(1)
	}
	boundaryLog := slog.Default().With("component", "boundaries")
	boundaryRepo, hasBoundaryRepo := repo.(database.BoundaryRepository)
	if !hasBoundaryRepo {
		slog.Error("repository does not support boundary loading")
		os.Exit(1)
	}
	// Assigned only when enabled: a nil *Loader in the interface would be non-nil.
	var boundaryLoader ingestor.BoundaryLoader
	var tempDirCheck func() string
	if enabled, boundaryCfg := boundaries.ConfigFromEnv(os.Getenv, ingestor.SchedulerLockTTL, boundaryLog); enabled {
		loader := boundaries.NewLoader(manifest, boundaryRepo, nil, boundaryCfg, boundaryLog)
		boundaryLoader, tempDirCheck = loader, loader.TempDirProblem
	} else {
		boundaryLog.Info("boundary loader disabled via BOUNDARY_LOADER_ENABLED=false; using the boundaries already stored")
	}
	adm1Lister, hasADM1Lister := repo.(boundaries.ADM1Lister)
	if !hasADM1Lister {
		slog.Error("repository cannot list the countries with loaded boundaries")
		os.Exit(1)
	}
	boundaryStatus := boundaries.NewStatusReporter(manifest, struct {
		database.BoundaryRepository
		boundaries.ADM1Lister
	}{boundaryRepo, adm1Lister})
	if tempDirCheck != nil {
		boundaryStatus.WithTempDirCheck(tempDirCheck)
	}
	// Which countries are ingested: enabled `adm1` manifest entries whose ADM1
	// rows are loaded (feature-continental-coverage spec §3). The scheduler
	// reads it at the start of every run and /ready evaluates over it.
	coverage := boundaries.NewCoverage(manifest, adm1Lister)

	schedulerCfg := ingestor.SchedulerConfigFromEnv(os.Getenv, slog.Default().With("component", "scheduler"))
	schedulerDone := ingestor.StartScheduler(ctx, repo, alertClient, boundaryLoader, ingestor.NewManifestCountries(coverage), schedulerCfg)
	alert.StartStalenessWatchdog(ctx, repo, alertClient, loadWatchdogConfigFromEnv(), slog.Default().With("component", "watchdog"))

	// ── Daily flood digest (feature-daily-flood-digest) ───────────────────────
	// A second Resend client scoped to DIGEST_TO recipients so the digest and
	// the operational alerts have independent recipient lists. No-op when
	// DIGEST_TO is unset.
	digestMailer := alert.NewClient(loadDigestConfigFromEnv(), slog.Default().With("component", "digest"))
	digest.StartDigestScheduler(ctx, repo, digestMailer, loadDigestSchedulerConfigFromEnv(), slog.Default().With("component", "digest"))

	// ── Middleware ────────────────────────────────────────────────────────────
	cache := handlers.NewResponseCache()

	// ── Handlers ──────────────────────────────────────────────────────────────
	healthLog := slog.Default().With("component", "health")
	healthHandler := handlers.NewHealthHandler(version, repo).WithBoundaryStatus(boundaryStatus).WithIngestedCountries(coverage).WithLogger(healthLog)
	eventHandler := handlers.NewEventHandler(repo, slog.Default().With("component", "events"))
	enrichmentStatsHandler := handlers.NewEnrichmentStatsHandler(repo)
	digestHandler := handlers.NewDigestHandler(repo, slog.Default().With("component", "digest"))

	// ── Context handler ───────────────────────────────────────────────────────
	// Configuration is read once here and injected (§2.6); the handler holds its
	// dependencies on a struct (§6.3).
	//
	// ⚠️ geoReader is a *geoip.Reader that is nil when no mmdb loaded. Assigning
	// it straight into the handlers.GeoLookup interface would produce a NON-nil
	// interface holding a nil pointer, and the first lookup would dereference it.
	// Convert only when it is actually non-nil.
	var geoLookup handlers.GeoLookup
	if geoReader != nil {
		geoLookup = geoReader
	}
	// Scoped loggers are constructed here and injected (§8.6) rather than each
	// subsystem reaching for slog.Default().
	contextLog := slog.Default().With("subsystem", "context")
	rateLimitLog := slog.Default().With("subsystem", "ratelimit")
	contextHandler := handlers.NewContextHandler(repo, geoLookup, handlers.LoadContextConfig(contextLog), contextLog)

	// Drift detector for TRUSTED_PROXY_CIDRS (chore-vps-access-hardening 5.2).
	// Logs ERROR — deliberately does NOT exit. A wrong trust list degrades
	// geolocation and rate-limit bucketing; refusing to boot over it would turn a
	// degradation into an outage, and would strand the operator with no service to
	// read the diagnosis from.
	handlers.VerifyGatewayTrusted(handlers.LoadProxyConfig(rateLimitLog), rateLimitLog)

	// ── Router ────────────────────────────────────────────────────────────────
	// v1 sub-mux: all /v1/* routes go through rate limiting.
	// /health, /live, /ready, and docs are also covered by a lighter global limiter.
	v1Mux := http.NewServeMux()
	v1Mux.Handle("GET /v1/events",
		cache.CacheMiddleware(http.HandlerFunc(eventHandler.ListEvents)),
	)
	v1Mux.HandleFunc("GET /v1/events/{id}", eventHandler.GetEventByID)
	v1Mux.HandleFunc("GET /v1/context", contextHandler.GetContext)
	v1Mux.Handle("GET /v1/enrichment-stats", enrichmentStatsHandler)
	v1Mux.HandleFunc("GET /v1/states", handlers.StatesHandler(repo))
	v1Mux.HandleFunc("GET /v1/digest/today.json", digestHandler.GetTodayDigest)

	mux := http.NewServeMux()
	mux.Handle("GET /live", handlers.LiveHandler(version))
	mux.Handle("GET /health", healthHandler)
	mux.Handle("GET /ready", handlers.NewReadinessHandler(version, repo).WithBoundaryStatus(boundaryStatus).WithIngestedCountries(coverage).WithLogger(healthLog))
	mux.Handle("GET /openapi.yaml", handlers.OpenAPISpecHandler())        // local docs/testing
	mux.Handle("GET /docs", handlers.SwaggerUIHandler())                  // local docs/testing
	mux.Handle("GET /docs/", handlers.SwaggerUIHandler())                 // local docs/testing
	mux.Handle("/v1/", handlers.RateLimitMiddleware(v1Mux, rateLimitLog)) // rate-limited v1 routes

	// Global middleware chain, outermost first: panic recovery, security headers,
	// CORS, and a light public limiter wrap everything. Recovery is outermost so
	// it also catches panics raised inside the other middleware; the security
	// headers it wraps are already set on the ResponseWriter by the time a
	// recovered 500 is written, so they still apply. See developers-go.md §6.7.
	globalHandler := handlers.RecoveryMiddleware(
		handlers.SecurityHeadersMiddleware(
			handlers.CORSMiddleware(
				handlers.GlobalRateLimitMiddleware(mux, rateLimitLog),
			),
		),
	)

	// ── HTTP server ───────────────────────────────────────────────────────────
	port := os.Getenv("API_PORT")
	if port == "" {
		port = "8080"
	}

	srv := &http.Server{
		Addr:         fmt.Sprintf(":%s", port),
		Handler:      globalHandler,
		ReadTimeout:  15 * time.Second,
		WriteTimeout: 30 * time.Second,
		IdleTimeout:  60 * time.Second,
	}

	go func() {
		slog.Info("VigilAfrica API starting", "addr", srv.Addr, "version", version)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			slog.Error("server error", "err", err)
			os.Exit(1)
		}
	}()

	// Block until shutdown signal
	<-ctx.Done()
	slog.Info("shutdown signal received — draining requests")

	// ServerShutdownBudget (25 s) covers the HTTP drain and the scheduler's
	// unwinding (alerts, then the lease release; at most 15 s, see
	// ingestor's shutdown budget), under the containers' 30 s
	// stop_grace_period.
	shutdownCtx, cancel := context.WithTimeout(context.Background(), ingestor.ServerShutdownBudget)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		slog.Error("graceful shutdown error", "err", err)
	}
	// The scheduler saw the same cancellation and has been unwinding meanwhile.
	// Wait for it (within the same budget) before the deferred repo.Close(): the
	// run in progress releases the scheduler lease through the pool, and a
	// release on a closed pool leaves the lease held for a whole TTL.
	select {
	case <-schedulerDone:
		slog.Info("scheduler stopped; lease released")
	case <-shutdownCtx.Done():
		slog.Warn("scheduler did not stop within the shutdown timeout; its lease will expire on its own")
	}
	slog.Info("server stopped cleanly")
}

func loadAlertConfigFromEnv() alert.Config {
	return alert.Config{
		ResendAPIKey: os.Getenv("RESEND_API_KEY"),
		FromEmail:    envOrDefault("ALERT_FROM_EMAIL", "VigilAfrica Alerts <alerts@vigilafrica.org>"),
		ToEmails:     alert.ParseRecipients(envOrDefaultTrimmed("ALERTS_TO", os.Getenv("ALERT_EMAIL_TO"))),
		Environment:  envOrDefaultTrimmed("APP_ENV", "unknown"),
	}
}

// loadDigestConfigFromEnv builds the Resend config for the daily digest. It
// reuses RESEND_API_KEY but has its own recipient list (DIGEST_TO) and From
// address (DIGEST_FROM), so the digest and operational alerts stay independent.
// Empty DIGEST_TO leaves the client disabled (no-op) — local/CI never send.
func loadDigestConfigFromEnv() alert.Config {
	return alert.Config{
		ResendAPIKey: os.Getenv("RESEND_API_KEY"),
		FromEmail:    envOrDefault("DIGEST_FROM", "VigilAfrica Digest <digest@vigilafrica.org>"),
		ToEmails:     alert.ParseRecipients(os.Getenv("DIGEST_TO")),
		Environment:  envOrDefaultTrimmed("APP_ENV", "unknown"),
	}
}

func loadDigestSchedulerConfigFromEnv() digest.SchedulerConfig {
	return digest.SchedulerConfig{
		Hour:        envHourOfDay("DIGEST_SCHEDULE_HOUR", 6),
		Environment: envOrDefaultTrimmed("APP_ENV", "unknown"),
	}
}

func loadWatchdogConfigFromEnv() alert.WatchdogConfig {
	return alert.WatchdogConfig{
		CheckInterval:      time.Duration(envPositiveInt("ALERT_STALENESS_CHECK_INTERVAL_MIN", 15)) * time.Minute,
		StalenessThreshold: time.Duration(envPositiveInt("ALERT_STALENESS_THRESHOLD_HOURS", 2)) * time.Hour,
	}
}

func envOrDefault(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

func envOrDefaultTrimmed(key, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(key)); value != "" {
		return value
	}
	return fallback
}

// envHourOfDay parses a UTC hour-of-day (0–23) env var, falling back on unset
// or out-of-range values.
func envHourOfDay(key string, fallback int) int {
	value := os.Getenv(key)
	if value == "" {
		return fallback
	}
	parsed, err := strconv.Atoi(value)
	if err != nil || parsed < 0 || parsed > 23 {
		slog.Warn("invalid hour-of-day env var; using default", "key", key, "value", value, "default", fallback)
		return fallback
	}
	return parsed
}

func envPositiveInt(key string, fallback int) int {
	value := os.Getenv(key)
	if value == "" {
		return fallback
	}
	parsed, err := strconv.Atoi(value)
	if err != nil || parsed <= 0 {
		slog.Warn("invalid positive integer env var; using default", "key", key, "value", value, "default", fallback)
		return fallback
	}
	return parsed
}
