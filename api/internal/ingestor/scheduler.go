package ingestor

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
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

// lockReleaseTimeout bounds the lock release, which runs on a fresh context so
// that a run ended by SIGTERM still frees the lease at once instead of leaving
// it to expire (the shutdown context is already cancelled by then).
const lockReleaseTimeout = 10 * time.Second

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

// RunConfig holds a run's pacing (feature-continental-coverage tasks 5.3, 5.6).
type RunConfig struct {
	// CountryPause is the pause between countries (INGEST_COUNTRY_PAUSE_MS,
	// default 1000), so a run's EONET requests (two per country) are spread
	// out instead of fired back to back.
	CountryPause time.Duration
	// RotationSlot is how long one starting country lasts: the scheduler's
	// interval, or an hour for cmd/ingest. See rotate.
	RotationSlot time.Duration

	// Injected by this package's tests (§9.11: no wall clock, no real sleeps);
	// zero values mean time.Now, a real pause and countryIngestTimeout.
	now            func() time.Time
	sleep          func(context.Context, time.Duration) error
	countryTimeout time.Duration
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

func (c RunConfig) timeout() time.Duration {
	if c.countryTimeout > 0 {
		return c.countryTimeout
	}
	return countryIngestTimeout
}

// DefaultCountryPause is INGEST_COUNTRY_PAUSE_MS's default.
const DefaultCountryPause = time.Second

// CountryPauseFromEnv reads INGEST_COUNTRY_PAUSE_MS (default 1000; 0 allowed).
// An invalid value is logged and replaced by the default, like the server's
// other operational settings.
func CountryPauseFromEnv(getenv func(string) string) time.Duration {
	v := strings.TrimSpace(getenv("INGEST_COUNTRY_PAUSE_MS"))
	if v == "" {
		return DefaultCountryPause
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 0 {
		slog.Warn("invalid INGEST_COUNTRY_PAUSE_MS; using default", "value", v, "default_ms", DefaultCountryPause.Milliseconds())
		return DefaultCountryPause
	}
	return time.Duration(n) * time.Millisecond
}

// StartScheduler launches a background goroutine that ingests the countries
// countries supplies at a configurable interval (F-012).
// Uses stdlib time.Ticker — no external deps.
//
// Every run — the one on startup and each tick — is RunOnce: take the
// scheduler lease, run the boundary loader (when boundaryLoader is non-nil),
// then ingest. The function returns as soon as the goroutine is launched, so
// boot never waits on a boundary download.
//
// Default interval: 60 minutes, configurable via INGEST_INTERVAL_MIN; 0 turns
// the whole scheduler off, boundary loader included. INGEST_COUNTRY_PAUSE_MS
// sets the pause between countries.
// The goroutine exits cleanly when ctx is cancelled (SIGTERM/SIGINT).
//
// The returned channel is closed when the goroutine has returned, after the
// run in progress has sent its alerts and released the scheduler lease
// (already closed when the scheduler is disabled). The caller must wait on it
// before closing the repository: releasing the lease needs the pool, and a
// release on a closed pool leaves the lease held until it expires
// (developers-go.md §7.1).
func StartScheduler(ctx context.Context, repo database.Repository, alertClient *alert.Client, boundaryLoader BoundaryLoader, countries CountrySource) <-chan struct{} {
	done := make(chan struct{})
	intervalMin := 60
	if v := os.Getenv("INGEST_INTERVAL_MIN"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			if n == 0 {
				slog.Info("scheduler: disabled via INGEST_INTERVAL_MIN=0")
				close(done)
				return done
			}
			if n > 0 {
				intervalMin = n
			}
		}
	}

	interval := time.Duration(intervalMin) * time.Minute
	cfg := RunConfig{CountryPause: CountryPauseFromEnv(os.Getenv), RotationSlot: interval}
	slog.Info("scheduler: starting",
		"interval_minutes", intervalMin,
		"country_pause_ms", cfg.CountryPause.Milliseconds(),
		"boundary_loader", boundaryLoader != nil,
	)

	go func() {
		defer close(done)
		// Run once immediately on startup so there is data on first boot
		slog.Info("scheduler: running initial ingestion on startup")
		RunOnce(ctx, repo, alertClient, boundaryLoader, countries, cfg)

		ticker := time.NewTicker(interval)
		defer ticker.Stop()

		for {
			select {
			case <-ctx.Done():
				slog.Info("scheduler: shutdown signal received — stopping")
				return
			case <-ticker.C:
				slog.Info("scheduler: tick — starting scheduled ingestion")
				RunOnce(ctx, repo, alertClient, boundaryLoader, countries, cfg)
			}
		}
	}()
	return done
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
// country, capped by countryIngestTimeout (4 minutes), or one boundary entry.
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
	// Stopped says why the run ended early ("" when every country was
	// attempted): "shutdown", "lease lost" or "country list unavailable".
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

	lockRepo, ok := repo.(schedulerLockRepository)
	if !ok {
		// No lease to take or renew: a repository without the lock (test doubles).
		runLocked(ctx, nil, "", boundaryLoader, ingest)
		return report
	}
	runLocked(ctx, lockRepo, schedulerLockHolder(), boundaryLoader, ingest)
	return report
}

// runLocked is one scheduler run: take the lease (when lockRepo is non-nil),
// load boundaries, ingest, release the lease. A run that finds the lease held
// does nothing, so a startup run that loses the race loads boundaries on the
// next tick instead. ingest receives the renewal function, which it calls
// before every country.
func runLocked(ctx context.Context, lockRepo schedulerLockRepository, holder string, boundaryLoader BoundaryLoader, ingest func(context.Context, func(context.Context) error)) {
	renew := func(context.Context) error { return nil }

	if lockRepo != nil {
		acquired, err := lockRepo.TryAcquireSchedulerLock(ctx, schedulerLockName, holder, schedulerLockTTL)
		if err != nil {
			slog.Error("scheduler: failed to acquire scheduler lock", "err", err)
			return
		}
		if !acquired {
			slog.Info("scheduler: another instance holds scheduler lock; skipping this run (boundary load and ingestion)")
			return
		}
		defer releaseSchedulerLock(ctx, lockRepo, holder)

		// Calling TryAcquire with our own holder extends the lease
		// (TryAcquireSchedulerLock in database/queries.go).
		renew = func(ctx context.Context) error {
			ok, err := lockRepo.TryAcquireSchedulerLock(ctx, schedulerLockName, holder, schedulerLockTTL)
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
				slog.Error("scheduler: lease lost during the boundary load; stopping this run", "err", err)
				return
			case ctx.Err() != nil:
				slog.Info("scheduler: context cancelled during the boundary load", "err", err)
				return
			default:
				slog.Error("scheduler: boundary load did not complete; ingesting on the boundaries already stored", "err", err)
			}
		}
	}

	ingest(ctx, renew)
}

// releaseSchedulerLock frees the lease on a fresh, short-lived context.
func releaseSchedulerLock(ctx context.Context, lockRepo schedulerLockRepository, holder string) {
	rctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), lockReleaseTimeout)
	defer cancel()
	if err := lockRepo.ReleaseSchedulerLock(rctx, schedulerLockName, holder); err != nil {
		slog.Error("scheduler: failed to release scheduler lock", "err", err)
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

// runAllCountries ingests every country the source supplies, in rotated order,
// pausing between countries and renewing the lease before each one. A failure
// for one country is recorded and alerted but does not stop the others; a
// failed or refused renewal stops the run (task 5.4), as does shutdown. The
// run's alerts (at most one failure email and one degraded email, task 5.7)
// are sent when it ends, however it ends.
func runAllCountries(ctx context.Context, repo database.Repository, alertClient *alert.Client, src CountrySource, cfg RunConfig, renew func(context.Context) error) RunReport {
	report := RunReport{Ran: true, StartedAt: cfg.clock()}
	alerts := &runAlerts{}
	defer alerts.flush(ctx, repo, alertClient)

	countries, err := src.IngestCountries(ctx)
	if err != nil {
		report.Stopped = "country list unavailable"
		slog.Error("scheduler: could not read the countries to ingest; skipping this run", "err", err)
		return report
	}
	if len(countries) == 0 {
		slog.Warn("scheduler: no country is ingested (no enabled country has loaded boundaries)")
		return report
	}
	countries = rotate(countries, report.StartedAt, cfg.RotationSlot)
	slog.Info("scheduler: ingestion started", "countries", len(countries), "first", countries[0].Code,
		"country_pause_ms", cfg.CountryPause.Milliseconds())

	// ONE budget per run: its answer cache is shared, its request allowance
	// and deadline are reset for every country (task 5.5).
	budget := NewRunBudget()
	metrics, hasMetrics := repo.(database.IngestionRunMetricsRecorder)

	for i, country := range countries {
		if i > 0 {
			if err := cfg.pause(ctx); err != nil {
				report.Stopped = "shutdown"
				slog.Info("scheduler: context cancelled between countries", "next", country.Code, "err", err)
				break
			}
		}
		if err := ctx.Err(); err != nil {
			report.Stopped = "shutdown"
			slog.Info("scheduler: context cancelled before country ingestion", "country", country.Code, "err", err)
			break
		}
		// Renew before every country (task 5.4): the country then has a whole
		// TTL, and countryIngestTimeout keeps it inside one.
		if err := renew(ctx); err != nil {
			report.Stopped = "lease lost"
			slog.Error("scheduler: lease renewal failed; stopping this run", "next", country.Code, "err", err)
			break
		}

		result, ingestErr := ingestCountry(ctx, repo, country, budget, cfg.timeout())
		report.Countries = append(report.Countries, CountryOutcome{Code: country.Code, Result: result, Err: ingestErr})
		if hasMetrics && result != nil && result.Run != nil && result.Run.ID > 0 {
			mctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), lockReleaseTimeout)
			if err := metrics.RecordIngestionRunMetrics(mctx, result.Run.ID, models.IngestionRunMetrics{
				SchedulerRunStartedAt: report.StartedAt, EONETRequests: result.EONETRequests, GDACSRequests: result.GDACSRequests,
			}); err != nil {
				slog.Warn("scheduler: could not record the run's request counts", "country", country.Code, "err", err)
			}
			cancel()
		}
		if ingestErr != nil && ctx.Err() != nil {
			// Stopped by shutdown mid-country: not the country's failure, and a
			// deploy must not email one. Its run row stays 'running' and is
			// never reported (completed runs only).
			report.Stopped = "shutdown"
			slog.Info("scheduler: shutdown during country ingestion", "country", country.Code, "err", ingestErr)
			break
		}
		alerts.record(ctx, repo, alertClient, country, result, ingestErr)
	}

	logRunSummary(report, cfg.clock())
	return report
}

func logRunSummary(r RunReport, now time.Time) {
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
	slog.Info("scheduler: ingestion finished",
		"duration_ms", now.Sub(r.StartedAt).Milliseconds(),
		"countries", len(r.Countries),
		"success", counts[models.RunStatusSuccess],
		"degraded", counts[models.RunStatusDegraded],
		"failure", counts[models.RunStatusFailure],
		"eonet_requests", eonet, "gdacs_requests", gdacs,
		"events_fetched", fetched, "events_stored", stored,
		"stopped", r.Stopped,
	)
}

// alertFlushTimeout bounds sending a run's alerts when it ends. They go out on
// a fresh context, like the lock release, so a run stopped by SIGTERM still
// sends what it found. Short, because Docker kills the container 10 s after
// SIGTERM and the lease release comes after the alerts.
const alertFlushTimeout = 5 * time.Second

// runAlerts collects one run's alerts (task 5.7): every failed country goes
// into one failure email, and every degraded country whose streak needs an
// email (degradedAlertAction returns send) into one degraded email. Both are
// sent when the run ends.
type runAlerts struct {
	failed   []*models.IngestionRun
	degraded []*models.IngestionRun
}

// record files one country's outcome.
func (a *runAlerts) record(ctx context.Context, repo database.Repository, alertClient *alert.Client, country CountryConfig, result *IngestResult, err error) {
	if alertClient == nil {
		return
	}
	if err != nil {
		a.failed = append(a.failed, failureAlertRun(result, err, country))
		return
	}
	if run := degradedToAlert(ctx, repo, alertClient, result, country); run != nil {
		a.degraded = append(a.degraded, run)
	}
}

// flush sends the run's emails: at most one for failures and one for degraded
// countries. After a successful degraded send every included run is marked
// alerted; after a failed one none is, so the next degraded run retries.
func (a *runAlerts) flush(ctx context.Context, repo database.Repository, alertClient *alert.Client) {
	if alertClient == nil || (len(a.failed) == 0 && len(a.degraded) == 0) {
		return
	}
	fctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), alertFlushTimeout)
	defer cancel()

	if len(a.failed) > 0 {
		if err := alertClient.SendIngestFailure(fctx, a.failed); err != nil {
			slog.Error("scheduler: failed to send failure alert", "countries", alertCodes(a.failed), "err", err)
		}
	}
	if len(a.degraded) == 0 {
		return
	}
	if err := alertClient.SendIngestFailure(fctx, a.degraded); err != nil {
		// Deliberately NOT marked: the next degraded run will retry.
		slog.Error("scheduler: failed to send degraded alert; will retry on the next degraded run",
			"countries", alertCodes(a.degraded), "err", err)
		return
	}
	deliveredAt := time.Now()
	for _, run := range a.degraded {
		if run.ID <= 0 {
			continue
		}
		if err := repo.MarkIngestionRunAlerted(fctx, run.ID, deliveredAt); err != nil {
			slog.Warn("scheduler: degraded alert sent but not recorded; next degraded run may re-alert",
				"country", run.CountryCode, "run_id", run.ID, "err", err)
		}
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
// MarkIngestionRunAlerted, between a successful send and recording it causes the
// next degraded run to send again. That is the deliberate trade: the opposite
// failure — recording before sending — can silence a real outage, and a
// duplicate email is the recoverable one (independent review, PR #280, round 2).
func degradedToAlert(ctx context.Context, repo database.Repository, alertClient *alert.Client, result *IngestResult, country CountryConfig) *models.IngestionRun {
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
		prev, lookupErr = repo.GetPreviousCompletedIngestionRun(ctx, country.Code, runID)
		if lookupErr != nil {
			slog.Warn("scheduler: could not read previous run; degraded alert will not be deduplicated",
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
			if err := repo.MarkIngestionRunAlerted(ctx, runID, *prev.AlertSentAt); err != nil {
				slog.Warn("scheduler: could not carry alerted flag; next degraded run may re-alert",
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
