package ingestor

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"vigilafrica/api/internal/alert"
	"vigilafrica/api/internal/boundaries"
	"vigilafrica/api/internal/database"
	"vigilafrica/api/internal/models"
)

const schedulerLockName = "ingestion-scheduler"

type schedulerLockRepository interface {
	TryAcquireSchedulerLock(ctx context.Context, lockName, holder string, ttl time.Duration) (bool, error)
	ReleaseSchedulerLock(ctx context.Context, lockName, holder string) error
}

// BoundaryLoader is the boundary step that runs at the start of every locked
// scheduler run, before ingestion (feature-continental-coverage spec §2, P1).
// renewLease extends the scheduler lease; it returns an error wrapping
// ErrLeaseLost when the lease could not be renewed, and the loader must then
// stop. An error wrapping ErrLeaseLost stops the whole run; any other error is
// logged and ingestion goes ahead. Implemented by boundaries.Loader.
type BoundaryLoader interface {
	Run(ctx context.Context, renewLease func(context.Context) error) error
}

// ErrLeaseLost: renewing the scheduler lease failed or another holder has it.
var ErrLeaseLost = errors.New("scheduler lease lost")

// Shutdown budget. Docker stops a container 30 s after SIGTERM
// (stop_grace_period in docker-compose.staging.yml and docker-compose.prod.yml),
// and cmd/server waits for the scheduler within ServerShutdownBudget (25 s).
// When a run ends — normally or by SIGTERM — it sends its alerts and releases
// the lease on fresh contexts, each step with its own budget, so a slow step
// cannot starve the next: the failure email, the degraded email, the batched
// alert_sent_at write, the lease release. 5 + 5 + 2 + 3 = 15 s at most, inside
// the 25 s.
const (
	alertSendBudget    = 5 * time.Second
	alertMarkBudget    = 2 * time.Second
	lockReleaseTimeout = 3 * time.Second
	// ServerShutdownBudget is how long cmd/server gives the HTTP drain and the
	// scheduler's unwinding together, under the containers' 30 s grace.
	ServerShutdownBudget = 25 * time.Second
)

// CountrySource supplies the countries one run ingests. It is read at the
// start of every run, so a country whose boundaries load during the day is
// picked up by the next run. Implemented by ManifestCountries.
type CountrySource interface {
	IngestCountries(ctx context.Context) ([]CountryConfig, error)
}

// ManifestCountries is the production CountrySource: enabled `adm1` manifest
// entries whose ADM1 rows are loaded (feature-continental-coverage spec §3).
type ManifestCountries struct{ coverage *boundaries.Coverage }

// NewManifestCountries builds the country source over the manifest and
// admin_boundaries.
func NewManifestCountries(c *boundaries.Coverage) *ManifestCountries {
	return &ManifestCountries{coverage: c}
}

// IngestCountries implements CountrySource.
func (m *ManifestCountries) IngestCountries(ctx context.Context) ([]CountryConfig, error) {
	entries, err := m.coverage.IngestedEntries(ctx)
	if err != nil {
		return nil, err
	}
	return CountriesFromEntries(entries), nil
}

// CountriesFromEntries converts manifest entries to ingestion configs, in order.
func CountriesFromEntries(entries []boundaries.Entry) []CountryConfig {
	out := make([]CountryConfig, 0, len(entries))
	for _, e := range entries {
		out = append(out, CountryConfig{Code: e.Code, Name: e.Name, BBox: e.BBox()})
	}
	return out
}

// Defaults for RunConfig.
const (
	// DefaultCountryPause is INGEST_COUNTRY_PAUSE_MS's default.
	DefaultCountryPause = time.Second
	// DefaultRunBudget is INGEST_RUN_BUDGET's default: below the hourly
	// interval, so a run ends before the next tick.
	DefaultRunBudget = 50 * time.Minute
	// DefaultEONETBreaker is INGEST_EONET_BREAKER's default: consecutive
	// countries whose EONET fetch failed upstream before the run stops.
	DefaultEONETBreaker = 5
)

// RunConfig holds a run's pacing and limits (feature-continental-coverage
// tasks 5.3–5.6). Build it with RunConfigFromEnv; the zero value of a field
// means its default.
type RunConfig struct {
	// CountryPause is the pause between countries (INGEST_COUNTRY_PAUSE_MS,
	// default 1000), so a run's EONET requests (two per country) are spread
	// out instead of fired back to back.
	CountryPause time.Duration
	// RotationSlot is how long one starting country lasts: the scheduler's
	// interval, or an hour for cmd/ingest. See rotate.
	RotationSlot time.Duration
	// RunBudget (INGEST_RUN_BUDGET, default 50m) stops a run from starting
	// new countries once spent. The countries not reached are not failures;
	// they go first next run (staleFirst). A run lasts at most RunBudget plus
	// the country in flight (countryBudget) and a pause.
	RunBudget time.Duration
	// EONETBreaker (INGEST_EONET_BREAKER, default 5; negative turns it off)
	// stops a run after this many consecutive countries whose EONET fetch
	// failed upstream: with EONET down, probing every country three times
	// helps nobody. The run's failure email says so once.
	EONETBreaker int
	// Log receives the scheduler's logs (developers-go.md §8.6); nil means
	// slog.Default().
	Log *slog.Logger

	// Injected by this package's tests (§9.11: no wall clock, no real
	// sleeps); zero values mean time.Now, a real pause, real deadlines and
	// the shutdown budgets above.
	now          func() time.Time
	sleep        func(context.Context, time.Duration) error
	withDeadline func(context.Context, time.Time) (context.Context, context.CancelFunc)
	sendBudget   time.Duration
	markBudget   time.Duration
	releaseAfter time.Duration
}

func (c RunConfig) clock() time.Time {
	if c.now != nil {
		return c.now()
	}
	return time.Now()
}

func (c RunConfig) pause(ctx context.Context) error {
	if c.sleep != nil {
		return c.sleep(ctx, c.CountryPause)
	}
	return sleepCtx(ctx, c.CountryPause)
}

func (c RunConfig) deadline(ctx context.Context, at time.Time) (context.Context, context.CancelFunc) {
	if c.withDeadline != nil {
		return c.withDeadline(ctx, at)
	}
	return context.WithDeadline(ctx, at)
}

func (c RunConfig) runBudget() time.Duration {
	if c.RunBudget > 0 {
		return c.RunBudget
	}
	return DefaultRunBudget
}

func (c RunConfig) breaker() int {
	if c.EONETBreaker == 0 {
		return DefaultEONETBreaker
	}
	return c.EONETBreaker
}

func (c RunConfig) logger() *slog.Logger {
	if c.Log != nil {
		return c.Log
	}
	return slog.Default()
}

func orDefault(d, def time.Duration) time.Duration {
	if d > 0 {
		return d
	}
	return def
}

// MaxDuration is the longest one run's ingestion can last: the run budget,
// then the country in flight and the pause before it.
func (c RunConfig) MaxDuration() time.Duration {
	return c.runBudget() + countryBudget + c.CountryPause
}

// RunConfigFromEnv reads INGEST_COUNTRY_PAUSE_MS (default 1000; 0 allowed),
// INGEST_RUN_BUDGET (Go duration, default 50m) and INGEST_EONET_BREAKER
// (default 5; 0 means the default, a negative value turns it off). Like the
// server's other operational settings, an invalid value is logged and replaced
// by its default. slot is the scheduler interval (the rotation slot). A run
// budget not below it is kept but warned about: a run that outlasts the
// interval never runs back to back with the next one (StartScheduler starts
// the next run at the first slot after the run ends, skipping the slots it
// overran), so a long run costs cadence, not overlap or a burst. Local
// measurements with a one-minute interval rely on that.
func RunConfigFromEnv(getenv func(string) string, slot time.Duration, log *slog.Logger) RunConfig {
	if log == nil {
		log = slog.Default()
	}
	cfg := RunConfig{CountryPause: DefaultCountryPause, RotationSlot: slot, RunBudget: DefaultRunBudget,
		EONETBreaker: DefaultEONETBreaker, Log: log}
	invalid := func(key, value string, def any) {
		log.Warn("invalid ingestion env var; using default", "key", key, "value", value, "default", def)
	}
	if v := strings.TrimSpace(getenv("INGEST_COUNTRY_PAUSE_MS")); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 0 {
			cfg.CountryPause = time.Duration(n) * time.Millisecond
		} else {
			invalid("INGEST_COUNTRY_PAUSE_MS", v, DefaultCountryPause.Milliseconds())
		}
	}
	if v := strings.TrimSpace(getenv("INGEST_RUN_BUDGET")); v != "" {
		if d, err := time.ParseDuration(v); err == nil && d > 0 {
			cfg.RunBudget = d
		} else {
			invalid("INGEST_RUN_BUDGET", v, DefaultRunBudget.String())
		}
	}
	if slot > 0 && cfg.RunBudget >= slot {
		log.Warn("INGEST_RUN_BUDGET is not below the scheduler interval; a run that overruns skips the slots it overran",
			"run_budget", cfg.RunBudget.String(), "interval", slot.String())
	}
	if v := strings.TrimSpace(getenv("INGEST_EONET_BREAKER")); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			cfg.EONETBreaker = n
		} else {
			invalid("INGEST_EONET_BREAKER", v, DefaultEONETBreaker)
		}
	}
	return cfg
}

// SchedulerConfig is what StartScheduler needs, read once in main (§2.6).
type SchedulerConfig struct {
	// Interval between runs (INGEST_INTERVAL_MIN, default 60); 0 turns the
	// whole scheduler off, boundary loader included.
	Interval time.Duration
	Run      RunConfig

	// Injected by this package's tests (§9.11); nil means RunOnce and a real
	// wait. The clock is Run's.
	runOnce func(context.Context)
	wait    func(context.Context, time.Duration) error
}

// SchedulerConfigFromEnv reads INGEST_INTERVAL_MIN and the RunConfig settings.
func SchedulerConfigFromEnv(getenv func(string) string, log *slog.Logger) SchedulerConfig {
	intervalMin := 60
	if v := strings.TrimSpace(getenv("INGEST_INTERVAL_MIN")); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 0 {
			intervalMin = n
		}
	}
	interval := time.Duration(intervalMin) * time.Minute
	return SchedulerConfig{Interval: interval, Run: RunConfigFromEnv(getenv, interval, log)}
}

// StartScheduler launches a background goroutine that ingests the countries
// countries supplies every cfg.Interval (F-012).
//
// Runs start on a grid of slots, cfg.Interval apart from the startup run.
// After each run the scheduler waits for the first slot after the run ended
// (nextSlot): a run that overran the interval skips the slots it overran
// instead of being followed at once by a queued tick, as a time.Ticker did
// (review round 2 of the continental ingestion PR).
//
// Every run — the one on startup and each tick — is RunOnce: take the
// scheduler lease, run the boundary loader (when boundaryLoader is non-nil),
// then ingest. The function returns as soon as the goroutine is launched, so
// boot never waits on a boundary download. An Interval of 0 turns the whole
// scheduler off, boundary loader included.
// The goroutine exits cleanly when ctx is cancelled (SIGTERM/SIGINT).
//
// The returned channel is closed when the goroutine has returned, after the
// run in progress has sent its alerts and released the scheduler lease
// (already closed when the scheduler is disabled). The caller must wait on it
// before closing the repository: releasing the lease needs the pool, and a
// release on a closed pool leaves the lease held until it expires
// (developers-go.md §7.1).
func StartScheduler(ctx context.Context, repo database.Repository, alertClient *alert.Client, boundaryLoader BoundaryLoader, countries CountrySource, cfg SchedulerConfig) <-chan struct{} {
	done := make(chan struct{})
	log := cfg.Run.logger()
	if cfg.Interval <= 0 {
		log.Info("scheduler: disabled via INGEST_INTERVAL_MIN=0")
		close(done)
		return done
	}
	if cfg.Run.RotationSlot <= 0 {
		cfg.Run.RotationSlot = cfg.Interval
	}
	log.Info("scheduler: starting",
		"interval_minutes", int(cfg.Interval/time.Minute),
		"country_pause_ms", cfg.Run.CountryPause.Milliseconds(),
		"run_budget", cfg.Run.runBudget().String(),
		"eonet_breaker", cfg.Run.breaker(),
		"boundary_loader", boundaryLoader != nil,
	)

	run := cfg.runOnce
	if run == nil {
		run = func(ctx context.Context) { RunOnce(ctx, repo, alertClient, boundaryLoader, countries, cfg.Run) }
	}
	wait := cfg.wait
	if wait == nil {
		wait = sleepCtx
	}

	go func() {
		defer close(done)
		first := cfg.Run.clock()
		// Run once immediately on startup so there is data on first boot
		log.Info("scheduler: running initial ingestion on startup")
		run(ctx)

		slot := int64(0)
		for {
			now := cfg.Run.clock()
			next, k := nextSlot(first, now, cfg.Interval)
			if skipped := k - slot - 1; skipped > 0 {
				log.Warn("scheduler: the run overran the interval; skipping the slots it overran",
					"skipped_slots", skipped, "next_run", next.UTC().Format(time.RFC3339))
			}
			slot = k
			// ctx is checked again after a nil wait: a shutdown that lands as the
			// timer fires can let the timer win the select (review round 3).
			if err := wait(ctx, next.Sub(now)); err != nil || ctx.Err() != nil {
				log.Info("scheduler: shutdown signal received — stopping")
				return
			}
			log.Info("scheduler: tick — starting scheduled ingestion")
			run(ctx)
		}
	}()
	return done
}

// nextSlot is the first slot strictly after now on the grid first + k *
// interval, and its index k (at least 1).
func nextSlot(first, now time.Time, interval time.Duration) (time.Time, int64) {
	k := int64(1)
	if now.After(first) {
		k = int64(now.Sub(first)/interval) + 1
	}
	return first.Add(time.Duration(k) * interval), k
}

// schedulerLockTTL bounds how long a crashed/disappeared scheduler holds the
// lock before another replica may take over. Decoupled from the ingestion
// interval (chore-post-v11-quality-sweep B2) — the previous coupling meant a
// crash at the start of a 60-minute interval left the lock orphaned for the
// whole interval.
//
// The lease is renewed between boundary-loader entries and before every
// country (feature-continental-coverage tasks 3.4 and 5.4), so a run may last
// far longer than the TTL while a crashed run still frees the lease within one
// TTL. What must stay under it is the longest step between two renewals: one
// country, bounded by countryBudget (4m30s, see eonet.go), or one boundary
// entry.
const schedulerLockTTL = 5 * time.Minute

// SchedulerLockTTL is schedulerLockTTL for callers that must stay under it
// (the boundary loader's BOUNDARY_TX_TIMEOUT).
const SchedulerLockTTL = schedulerLockTTL

// RunReport summarises one run.
type RunReport struct {
	// Ran is false when the run did nothing: the lease was held elsewhere or
	// could not be taken, or the boundary step stopped the run.
	Ran bool
	// StartedAt is the start of the ingestion, shared by every country run of
	// this run (ingestion_runs.scheduler_run_started_at).
	StartedAt time.Time
	// Countries holds each country attempted, in run order.
	Countries []CountryOutcome
	// NotReached holds the countries the run did not start, when it stopped
	// early: they are not failures, and go first next run.
	NotReached []string
	// Stopped says why the run ended early ("" when every country was
	// attempted): "shutdown", "lease lost", "run budget spent",
	// "EONET unavailable" or "country list unavailable".
	Stopped string
}

// CountryOutcome is one country's result in a run.
type CountryOutcome struct {
	Code   string
	Result *IngestResult
	Err    error
}

// RunOnce is one scheduler run: take the lease, load boundaries, ingest every
// country the source supplies, send the run's alerts, release the lease. The
// scheduler calls it on startup and on every tick; cmd/ingest calls it once
// (feature-continental-coverage task 5.2), so a manual run takes the same
// lease and pacing and never writes while a boundary load is open.
func RunOnce(ctx context.Context, repo database.Repository, alertClient *alert.Client, boundaryLoader BoundaryLoader, countries CountrySource, cfg RunConfig) RunReport {
	var report RunReport
	ingest := func(ctx context.Context, renew func(context.Context) error) {
		report = runAllCountries(ctx, repo, alertClient, countries, cfg, renew)
	}
	release := orDefault(cfg.releaseAfter, lockReleaseTimeout)

	lockRepo, ok := repo.(schedulerLockRepository)
	if !ok {
		// No lease to take or renew: a repository without the lock (test doubles).
		runLocked(ctx, nil, "", boundaryLoader, ingest, release, cfg.logger())
		return report
	}
	runLocked(ctx, lockRepo, schedulerLockHolder(), boundaryLoader, ingest, release, cfg.logger())
	return report
}

// runLocked is one scheduler run: take the lease (when lockRepo is non-nil),
// load boundaries, ingest, release the lease (on a fresh context bounded by
// release, so a run ended by SIGTERM still frees it at once). A run that finds
// the lease held does nothing, so a startup run that loses the race loads
// boundaries on the next tick instead. ingest receives the renewal function,
// which it calls before every country.
func runLocked(ctx context.Context, lockRepo schedulerLockRepository, holder string, boundaryLoader BoundaryLoader,
	ingest func(context.Context, func(context.Context) error), release time.Duration, log *slog.Logger) {
	renew := func(context.Context) error { return nil }

	if lockRepo != nil {
		acquired, err := lockRepo.TryAcquireSchedulerLock(ctx, schedulerLockName, holder, schedulerLockTTL)
		if err != nil {
			log.Error("scheduler: failed to acquire scheduler lock", "err", err)
			return
		}
		if !acquired {
			log.Info("scheduler: another instance holds scheduler lock; skipping this run (boundary load and ingestion)")
			return
		}
		defer releaseSchedulerLock(ctx, lockRepo, holder, release, log)

		// Calling TryAcquire with our own holder extends the lease
		// (TryAcquireSchedulerLock in database/queries.go).
		renew = func(ctx context.Context) error {
			rctx, cancel := context.WithTimeout(ctx, dbCallTimeout)
			defer cancel()
			ok, err := lockRepo.TryAcquireSchedulerLock(rctx, schedulerLockName, holder, schedulerLockTTL)
			if err != nil {
				return fmt.Errorf("%w: %w", ErrLeaseLost, err)
			}
			if !ok {
				return fmt.Errorf("%w: held by another instance", ErrLeaseLost)
			}
			return nil
		}
	}

	if boundaryLoader != nil {
		if err := boundaryLoader.Run(ctx, renew); err != nil {
			switch {
			case errors.Is(err, ErrLeaseLost):
				log.Error("scheduler: lease lost during the boundary load; stopping this run", "err", err)
				return
			case ctx.Err() != nil:
				log.Info("scheduler: context cancelled during the boundary load", "err", err)
				return
			default:
				log.Error("scheduler: boundary load did not complete; ingesting on the boundaries already stored", "err", err)
			}
		}
	}

	ingest(ctx, renew)
}

// releaseSchedulerLock frees the lease on a fresh, short-lived context.
func releaseSchedulerLock(ctx context.Context, lockRepo schedulerLockRepository, holder string, budget time.Duration, log *slog.Logger) {
	rctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), budget)
	defer cancel()
	if err := lockRepo.ReleaseSchedulerLock(rctx, schedulerLockName, holder); err != nil {
		log.Error("scheduler: failed to release scheduler lock", "err", err)
	}
}

func schedulerLockHolder() string {
	host, err := os.Hostname()
	if err != nil || host == "" {
		host = "unknown-host"
	}
	return fmt.Sprintf("%s:%d", host, os.Getpid())
}

// rotate returns countries starting at slot floor(now / slot) modulo the
// number of countries, then in manifest order (task 5.6). Consecutive ticks
// start one country later, and a restart starts where the clock says rather
// than at the first country. Derived from the clock, not persisted: there is
// no state to lose or write. With an hourly interval and 46 countries each
// country starts a run once every 46 hours.
func rotate(countries []CountryConfig, now time.Time, slot time.Duration) []CountryConfig {
	n := len(countries)
	if n == 0 {
		return countries
	}
	secs := int64(slot / time.Second)
	if secs <= 0 {
		secs = int64(time.Hour / time.Second)
	}
	start := int((now.Unix() / secs) % int64(n))
	if start < 0 {
		start += n
	}
	out := make([]CountryConfig, 0, n)
	out = append(out, countries[start:]...)
	return append(out, countries[:start]...)
}

// staleFirst puts first the countries the latest scheduler run did not
// complete: never run, or whose last completed run belongs to an earlier
// scheduler run (that run's budget ran out, the EONET breaker or a shutdown
// stopped it before them, or their row was left 'running'). The latest
// scheduler run is the newest scheduler_run_started_at among the last runs.
// Those countries go oldest completion first (never run first), ties in the
// rotated order (not by country code: on a fresh database every country ties,
// and the rotation must still decide who starts); the others keep the rotated
// order. With every country reached last time, the rotated order stands.
//
// The latest scheduler run is the batch of the newest row by id, not the
// greatest batch timestamp: the lease serialises runs, so ids follow run order
// across replicas, while each replica stamps the batch with its own clock and
// one running ahead would otherwise keep an older batch "latest" (review
// round 3). Rows before migration 000020 carry no batch and are skipped.
//
// ⚠️ Before review round 2 this compared each country's last start with a
// cutoff of one and a half slots, so a country done early in the previous run
// could precede one that run never reached.
func staleFirst(countries []CountryConfig, last map[string]*models.IngestionRun) []CountryConfig {
	var newest *models.IngestionRun
	for _, r := range last {
		if r == nil || r.SchedulerRunStartedAt == nil {
			continue
		}
		if newest == nil || r.ID > newest.ID ||
			(r.ID == newest.ID && r.SchedulerRunStartedAt.After(*newest.SchedulerRunStartedAt)) {
			newest = r
		}
	}
	var latest time.Time
	if newest != nil {
		latest = *newest.SchedulerRunStartedAt
	}
	stale := make([]CountryConfig, 0, len(countries))
	fresh := make([]CountryConfig, 0, len(countries))
	for _, c := range countries {
		if r := last[c.Code]; r == nil || r.SchedulerRunStartedAt == nil || !r.SchedulerRunStartedAt.Equal(latest) {
			stale = append(stale, c)
		} else {
			fresh = append(fresh, c)
		}
	}
	finished := func(code string) time.Time {
		r := last[code]
		switch {
		case r == nil:
			return time.Time{}
		case r.CompletedAt != nil:
			return *r.CompletedAt
		default:
			return r.StartedAt
		}
	}
	sort.SliceStable(stale, func(i, j int) bool {
		// The zero time (never run) sorts first; SliceStable keeps ties in
		// the rotated order.
		return finished(stale[i].Code).Before(finished(stale[j].Code))
	})
	return append(stale, fresh...)
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

func countryCount(n int) string {
	if n == 1 {
		return "1 country"
	}
	return fmt.Sprintf("%d countries", n)
}

func codesOf(cs []CountryConfig) []string {
	out := make([]string, 0, len(cs))
	for _, c := range cs {
		out = append(out, c.Code)
	}
	return out
}

// runAllCountries ingests every country the source supplies, stale first then
// in rotated order, pausing between countries. Before each country it takes
// the country's start time and renews the lease; the country then runs under
// countryBudget from that start (create, fetch and store, complete, dedupe),
// so it cannot outlive the lease. A failure for one country is recorded and
// alerted but does not stop the others. What stops the run: shutdown, a
// failed or refused renewal, the run budget (task 5.5's run-level bound), and
// the EONET circuit breaker. The run's alerts (at most one failure email and
// one degraded email, task 5.7) are sent when it ends, however it ends.
func runAllCountries(ctx context.Context, repo database.Repository, alertClient *alert.Client, src CountrySource, cfg RunConfig, renew func(context.Context) error) RunReport {
	log := cfg.logger()
	report := RunReport{Ran: true, StartedAt: cfg.clock()}
	alerts := &runAlerts{log: log}
	defer alerts.flush(ctx, repo, alertClient, cfg)

	lctx, cancel := context.WithTimeout(ctx, dbCallTimeout)
	countries, err := src.IngestCountries(lctx)
	cancel()
	if err != nil {
		report.Stopped = "country list unavailable"
		log.Error("scheduler: could not read the countries to ingest; skipping this run", "err", err)
		return report
	}
	if len(countries) == 0 {
		log.Warn("scheduler: no country is ingested (no enabled country has loaded boundaries)")
		return report
	}
	countries = rotate(countries, report.StartedAt, cfg.RotationSlot)
	lctx, cancel = context.WithTimeout(ctx, dbCallTimeout)
	last, err := repo.GetLastIngestionRunAllCountries(lctx)
	cancel()
	if err != nil {
		log.Warn("scheduler: could not read the last runs; keeping the rotated order", "err", err)
	} else {
		countries = staleFirst(countries, last)
	}
	log.Info("scheduler: ingestion started", "countries", len(countries), "first", countries[0].Code,
		"country_pause_ms", cfg.CountryPause.Milliseconds(), "run_budget", cfg.runBudget().String())

	// ONE budget per run: its answer cache is shared, its request allowance
	// and deadline are reset for every country (task 5.5).
	budget := NewRunBudget()
	eonetDown := 0

	for i, country := range countries {
		if i > 0 {
			if err := cfg.pause(ctx); err != nil {
				report.Stopped, report.NotReached = "shutdown", codesOf(countries[i:])
				log.Info("scheduler: context cancelled between countries", "next", country.Code, "err", err)
				break
			}
		}
		if err := ctx.Err(); err != nil {
			report.Stopped, report.NotReached = "shutdown", codesOf(countries[i:])
			log.Info("scheduler: context cancelled before country ingestion", "country", country.Code, "err", err)
			break
		}
		start := cfg.clock()
		if spent := start.Sub(report.StartedAt); spent >= cfg.runBudget() {
			report.Stopped, report.NotReached = "run budget spent", codesOf(countries[i:])
			log.Warn("scheduler: run budget spent; the remaining countries go first next run",
				"run_budget", cfg.runBudget().String(), "not_reached", report.NotReached)
			break
		}

		// The country's whole lifecycle runs under one deadline, start +
		// countryBudget; the lease, renewed after start, lasts at least until
		// start + schedulerLockTTL.
		fin, cancelFin := cfg.deadline(ctx, start.Add(countryBudget))
		if err := renew(fin); err != nil {
			cancelFin()
			report.Stopped, report.NotReached = "lease lost", codesOf(countries[i:])
			log.Error("scheduler: lease renewal failed; stopping this run", "next", country.Code, "err", err)
			break
		}
		work, cancelWork := cfg.deadline(fin, start.Add(countryWorkBudget))
		result, ingestErr := ingestCountry(fin, work, repo, country, budget, report.StartedAt)
		cancelWork()
		report.Countries = append(report.Countries, CountryOutcome{Code: country.Code, Result: result, Err: ingestErr})
		if ingestErr != nil && ctx.Err() != nil {
			// Stopped by shutdown mid-country: not the country's failure, and a
			// deploy must not email one. Its run row may stay 'running'; it is
			// never reported (completed runs only).
			cancelFin()
			report.Stopped, report.NotReached = "shutdown", codesOf(countries[i+1:])
			log.Info("scheduler: shutdown during country ingestion", "country", country.Code, "err", ingestErr)
			break
		}
		alerts.record(fin, repo, alertClient, country, result, ingestErr)
		cancelFin()

		if errors.Is(ingestErr, ErrEONETUnavailable) {
			eonetDown++
		} else {
			eonetDown = 0
		}
		if b := cfg.breaker(); b > 0 && eonetDown >= b && i < len(countries)-1 {
			report.Stopped, report.NotReached = "EONET unavailable", codesOf(countries[i+1:])
			note := fmt.Sprintf("EONET unavailable: %d consecutive countries could not be fetched, so the run stopped; "+
				"%s skipped (%s). They go first next run.", eonetDown, countryCount(len(report.NotReached)),
				strings.Join(report.NotReached, ", "))
			alerts.notes = append(alerts.notes, note)
			log.Error("scheduler: EONET circuit breaker opened; stopping this run",
				"consecutive_failures", eonetDown, "not_reached", report.NotReached)
			break
		}
	}

	logRunSummary(log, report, cfg.clock())
	return report
}

func logRunSummary(log *slog.Logger, r RunReport, now time.Time) {
	counts := map[models.IngestionRunStatus]int{}
	var eonet, gdacs, fetched, stored int
	for _, c := range r.Countries {
		status, _ := runOutcome(c.Result, c.Err)
		counts[status]++
		if c.Result != nil {
			eonet += c.Result.EONETRequests
			gdacs += c.Result.GDACSRequests
			fetched += c.Result.EventsFetched
			stored += c.Result.EventsStored
		}
	}
	// §8.8: the "ingestion started" / "ingestion complete" pair.
	log.Info("scheduler: ingestion complete",
		"duration_ms", now.Sub(r.StartedAt).Milliseconds(),
		"countries", len(r.Countries),
		"success", counts[models.RunStatusSuccess],
		"degraded", counts[models.RunStatusDegraded],
		"failure", counts[models.RunStatusFailure],
		"eonet_requests", eonet, "gdacs_requests", gdacs,
		"events_fetched", fetched, "events_stored", stored,
		"stopped", r.Stopped, "not_reached", len(r.NotReached),
	)
}

// runAlerts collects one run's alerts (task 5.7): every failed country, plus
// run-level notes (the EONET breaker), go into one failure email, and every
// degraded country whose streak needs an email (degradedAlertAction returns
// send) into one degraded email. Both are sent when the run ends.
type runAlerts struct {
	log      *slog.Logger
	failed   []*models.IngestionRun
	degraded []*models.IngestionRun
	notes    []string
}

// record files one country's outcome. ctx is the country's own context, so
// the dedupe lookups stay inside the country's budget.
func (a *runAlerts) record(ctx context.Context, repo database.Repository, alertClient *alert.Client, country CountryConfig, result *IngestResult, err error) {
	if alertClient == nil {
		return
	}
	if err != nil {
		a.failed = append(a.failed, failureAlertRun(result, err, country))
		return
	}
	if run := degradedToAlert(ctx, repo, alertClient, result, country, a.log); run != nil {
		a.degraded = append(a.degraded, run)
	}
}

// flush sends the run's emails: at most one for failures (with any notes) and
// one for degraded countries. Each send has its own budget on a fresh context,
// so a slow failure email cannot stop the degraded one, and the run's own
// context being cancelled (SIGTERM) does not stop either. After a delivered
// degraded email every included run is marked alerted in one statement, with
// its own budget, so a delivered email is recorded for all its runs or none;
// after a failed send none is, so the next degraded run retries.
func (a *runAlerts) flush(ctx context.Context, repo database.Repository, alertClient *alert.Client, cfg RunConfig) {
	if alertClient == nil || (len(a.failed) == 0 && len(a.degraded) == 0 && len(a.notes) == 0) {
		return
	}
	base := context.WithoutCancel(ctx)
	send := orDefault(cfg.sendBudget, alertSendBudget)

	if len(a.failed) > 0 || len(a.notes) > 0 {
		sctx, cancel := context.WithTimeout(base, send)
		if err := alertClient.SendIngestFailure(sctx, a.failed, a.notes...); err != nil {
			a.log.Error("scheduler: failed to send failure alert", "countries", alertCodes(a.failed), "err", err)
		}
		cancel()
	}
	if len(a.degraded) == 0 {
		return
	}
	sctx, cancel := context.WithTimeout(base, send)
	err := alertClient.SendIngestFailure(sctx, a.degraded)
	cancel()
	if err != nil {
		// Deliberately NOT marked: the next degraded run will retry.
		a.log.Error("scheduler: failed to send degraded alert; will retry on the next degraded run",
			"countries", alertCodes(a.degraded), "err", err)
		return
	}
	ids := make([]int64, 0, len(a.degraded))
	for _, run := range a.degraded {
		if run.ID > 0 {
			ids = append(ids, run.ID)
		}
	}
	mctx, cancel := context.WithTimeout(base, orDefault(cfg.markBudget, alertMarkBudget))
	defer cancel()
	if err := repo.MarkIngestionRunsAlerted(mctx, ids, time.Now()); err != nil {
		a.log.Warn("scheduler: degraded alert sent but not recorded; next degraded run may re-alert",
			"countries", alertCodes(a.degraded), "err", err)
	}
}

func alertCodes(runs []*models.IngestionRun) []string {
	codes := make([]string, 0, len(runs))
	for _, r := range runs {
		codes = append(codes, r.CountryCode)
	}
	return codes
}

// degradedAction is what to do about a completed run's degraded status.
type degradedAction int

const (
	degradedNoAlert degradedAction = iota // run is not degraded
	degradedSend                          // first degraded run of a streak, or the last send failed
	degradedCarry                         // streak already alerted: record that, do not re-send
)

// degradedAlertAction decides whether a completed run warrants a degraded alert.
//
// It alerts once per degraded STREAK, keyed on DELIVERY rather than on status
// (independent review, PR #280):
//   - prev is the previous COMPLETED run for the country (never a 'running'
//     row: an orphaned one would otherwise mask the streak and re-send).
//   - The alert is suppressed only if prev was degraded AND its alert was
//     actually delivered. If the last send failed, AlertSentAt is unset and this
//     run retries, instead of the streak being silenced forever.
//   - A lookup error errs towards sending: a duplicate email is recoverable, a
//     silent outage is the failure this change exists to remove.
func degradedAlertAction(result *IngestResult, prev *models.IngestionRun, lookupErr error) degradedAction {
	if status, _ := runOutcome(result, nil); status != models.RunStatusDegraded {
		return degradedNoAlert
	}
	if lookupErr == nil && prev != nil && prev.Status == models.RunStatusDegraded && prev.AlertSentAt != nil {
		return degradedCarry
	}
	return degradedSend
}

// degradedToAlert applies degradedAlertAction for a completed run. It returns
// the run record to include in the run's degraded email (action send), or nil.
// A carry is recorded at once; the send happens when the run ends
// (runAlerts.flush), which marks the run alerted only after delivery.
//
// ⚠️ Delivery is AT-LEAST-ONCE per streak, not exactly-once. A crash, or a failed
// MarkIngestionRunsAlerted, between a successful send and recording it causes the
// next degraded run to send again. That is the deliberate trade: the opposite
// failure — recording before sending — can silence a real outage, and a
// duplicate email is the recoverable one (independent review, PR #280, round 2).
func degradedToAlert(ctx context.Context, repo database.Repository, alertClient *alert.Client, result *IngestResult, country CountryConfig, log *slog.Logger) *models.IngestionRun {
	// Disabled alerting must be checked BEFORE dedupe: SendIngestFailure returns
	// nil without sending when unconfigured, and recording that as delivered
	// would silence the streak once alerting is configured mid-outage.
	if !alertClient.Enabled() {
		// §8.3: a recoverable anomaly a human should know about is logged at Warn,
		// not dropped. The failure path gets this warning from SendIngestFailure;
		// the degraded path returns before reaching it, so it warns here
		// (independent review, PR #280, round 4).
		if status, _ := runOutcome(result, nil); status == models.RunStatusDegraded {
			// Through the client's own logger (§8.6) so a test can capture it
			// without swapping the process-wide default (§9.5).
			alertClient.Logger().Warn("scheduler: run is degraded but alerting is disabled (RESEND_API_KEY or recipients unset); no email was sent",
				"country", country.Code)
		}
		return nil
	}

	var runID int64
	if result != nil && result.Run != nil {
		runID = result.Run.ID
	}

	var prev *models.IngestionRun
	var lookupErr error
	if runID > 0 {
		lctx, cancel := context.WithTimeout(ctx, dbCallTimeout)
		prev, lookupErr = repo.GetPreviousCompletedIngestionRun(lctx, country.Code, runID)
		cancel()
		if lookupErr != nil {
			log.Warn("scheduler: could not read previous run; degraded alert will not be deduplicated",
				"country", country.Code, "err", lookupErr)
		}
	} else {
		// No run row was written, so there is nothing to dedupe against or mark.
		lookupErr = errors.New("no persisted run record")
	}

	switch degradedAlertAction(result, prev, lookupErr) {
	case degradedCarry:
		if runID > 0 {
			// Carry the streak's ORIGINAL delivery time, not now: nothing was sent.
			mctx, cancel := context.WithTimeout(ctx, dbCallTimeout)
			err := repo.MarkIngestionRunsAlerted(mctx, []int64{runID}, *prev.AlertSentAt)
			cancel()
			if err != nil {
				log.Warn("scheduler: could not carry alerted flag; next degraded run may re-alert",
					"country", country.Code, "run_id", runID, "err", err)
			}
		}
		return nil
	case degradedSend:
		return degradedAlertRun(result, country)
	default:
		return nil
	}
}

// degradedAlertRun is the run record sent with a degraded alert. It prefers the
// persisted record; if the run row could not be written it is rebuilt from the
// result, so a database hiccup cannot suppress the alert.
func degradedAlertRun(result *IngestResult, country CountryConfig) *models.IngestionRun {
	if result != nil && result.Run != nil {
		return result.Run
	}
	status, msg := runOutcome(result, nil)
	run := &models.IngestionRun{StartedAt: time.Now(), CountryCode: country.Code, Status: status, Error: msg}
	if result != nil {
		run.EventsFetched, run.EventsStored = result.EventsFetched, result.EventsStored
	}
	return run
}

func failureAlertRun(result *IngestResult, ingestErr error, country CountryConfig) *models.IngestionRun {
	if result != nil && result.Run != nil {
		return result.Run
	}

	errMsg := ""
	if ingestErr != nil {
		errMsg = ingestErr.Error()
	}
	fetched := 0
	stored := 0
	if result != nil {
		fetched = result.EventsFetched
		stored = result.EventsStored
	}
	return &models.IngestionRun{
		StartedAt:     time.Now(),
		CountryCode:   country.Code,
		Status:        models.RunStatusFailure,
		EventsFetched: fetched,
		EventsStored:  stored,
		Error:         &errMsg,
	}
}
