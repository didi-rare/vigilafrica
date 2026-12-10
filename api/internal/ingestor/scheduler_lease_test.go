package ingestor

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"vigilafrica/api/internal/alert"
	"vigilafrica/api/internal/models"
)

// Tests for the run's bounds (review of the continental ingestion PR): the
// lease invariant over a country's whole lifecycle, the run budget, the EONET
// circuit breaker and the shutdown budget. Time is a fake clock throughout
// (§9.11): a deadline fires when a test moves the clock, never on its own.

// fakeClock is a manual clock. Deadlines made by WithDeadline fire when Set
// moves the clock to or past them.
type fakeClock struct {
	mu     sync.Mutex
	now    time.Time
	timers []fakeTimer
}

type fakeTimer struct {
	at   time.Time
	fire func()
}

func newFakeClock(t time.Time) *fakeClock { return &fakeClock{now: t} }

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeClock) Advance(d time.Duration) { c.Set(c.Now().Add(d)) }

func (c *fakeClock) Set(t time.Time) {
	c.mu.Lock()
	c.now = t
	var due []func()
	kept := c.timers[:0]
	for _, tm := range c.timers {
		if tm.at.After(t) {
			kept = append(kept, tm)
		} else {
			due = append(due, tm.fire)
		}
	}
	c.timers = kept
	c.mu.Unlock()
	for _, fire := range due {
		fire()
	}
}

// WithDeadline is context.WithDeadline on this clock: when it fires, the
// context's cause is context.DeadlineExceeded, as with a real deadline.
func (c *fakeClock) WithDeadline(parent context.Context, at time.Time) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancelCause(parent)
	expire := func() { cancel(context.DeadlineExceeded) }
	c.mu.Lock()
	if at.After(c.now) {
		c.timers = append(c.timers, fakeTimer{at: at, fire: expire})
		c.mu.Unlock()
	} else {
		c.mu.Unlock()
		expire()
	}
	return ctx, func() { cancel(context.Canceled) }
}

// leaseLock is the scheduler lock on the fake clock: a lease another holder
// can take only once it has expired, as in TryAcquireSchedulerLock. The
// lease's TTL starts when the database runs the statement (at the call), and
// a granted call then takes `latency` to return, as a round trip does; grants
// records when each grant was made.
type leaseLock struct {
	lmu      sync.Mutex
	clock    *fakeClock
	holder   string
	until    time.Time
	releases int
	latency  time.Duration
	grants   []time.Time
}

func (l *leaseLock) TryAcquireSchedulerLock(_ context.Context, _, holder string, ttl time.Duration) (bool, error) {
	l.lmu.Lock()
	now := l.clock.Now()
	if l.holder != "" && l.holder != holder && now.Before(l.until) {
		l.lmu.Unlock()
		return false, nil
	}
	l.holder, l.until = holder, now.Add(ttl)
	l.grants = append(l.grants, now)
	l.lmu.Unlock()
	l.clock.Advance(l.latency)
	return true, nil
}

func (l *leaseLock) grant(i int) time.Time {
	l.lmu.Lock()
	defer l.lmu.Unlock()
	return l.grants[i]
}

func (l *leaseLock) ReleaseSchedulerLock(_ context.Context, _, holder string) error {
	l.lmu.Lock()
	defer l.lmu.Unlock()
	if l.holder == holder {
		l.holder = ""
	}
	l.releases++
	return nil
}

func (l *leaseLock) expiry() time.Time {
	l.lmu.Lock()
	defer l.lmu.Unlock()
	return l.until
}

// phaseRepo is a run ledger with the lease whose phase `block` never returns
// the first time it is reached, until its context ends.
type phaseRepo struct {
	*runLedger
	*leaseLock
	block   string
	entered chan string
	held    atomic.Bool
}

func (r *phaseRepo) hold(ctx context.Context, phase string) bool {
	if r.block != phase || !r.held.CompareAndSwap(false, true) {
		return false
	}
	r.entered <- phase
	<-ctx.Done()
	return true
}

func (r *phaseRepo) CreateIngestionRun(ctx context.Context, startedAt time.Time, country string) (int64, error) {
	if r.hold(ctx, "create") {
		return 0, ctx.Err()
	}
	return r.runLedger.CreateIngestionRun(ctx, startedAt, country)
}

func (r *phaseRepo) UpsertEvent(ctx context.Context, _ models.Event, _ string) error {
	if r.hold(ctx, "store") {
		return ctx.Err()
	}
	return nil
}

func (r *phaseRepo) CompleteIngestionRun(ctx context.Context, id int64, c models.IngestionRunCompletion) error {
	if r.hold(ctx, "complete") {
		return ctx.Err()
	}
	return r.runLedger.CompleteIngestionRun(ctx, id, c)
}

func (r *phaseRepo) GetPreviousCompletedIngestionRun(ctx context.Context, country string, before int64) (*models.IngestionRun, error) {
	if r.hold(ctx, "dedupe") {
		return nil, ctx.Err()
	}
	return r.runLedger.GetPreviousCompletedIngestionRun(ctx, country, before)
}

// phaseWorld serves what each phase needs to be reached: a point wildfire to
// store, the polygon flood (degraded, GDACS answers 500) to dedupe, nothing
// otherwise. The fetch phase holds country A's first EONET request.
func phaseWorld(t *testing.T, repo *phaseRepo) (*alert.Client, *fakeResend) {
	t.Helper()
	const flood = `{"events":[{"id":"EONET_22248","title":"Flood in Cameroon 1104078",
		"categories":[{"id":"floods"}],
		"sources":[{"id":"GDACS","url":"https://www.gdacs.org/report.aspx?eventtype=FL&eventid=1104078"}],
		"geometry":[{"date":"2026-08-03T20:00:00Z","type":"Polygon","coordinates":[[[4.377,9.216],[4.828,9.216],[4.828,9.569],[4.377,9.569],[4.377,9.216]]]}]}]}`
	eonet := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("bbox") == bboxParam(countryA) && repo.hold(r.Context(), "fetch") {
			return
		}
		switch {
		case r.URL.Query().Get("status") == "closed":
			_, _ = fmt.Fprint(w, emptyEventsBody)
		case repo.block == "store":
			_, _ = fmt.Fprint(w, okBody)
		case repo.block == "dedupe":
			_, _ = fmt.Fprint(w, flood)
		default:
			_, _ = fmt.Fprint(w, emptyEventsBody)
		}
	}))
	t.Cleanup(eonet.Close)
	t.Cleanup(installTestServer(t, eonet))
	t.Cleanup(installInstantSleep(t))
	gdacsStub(t, status(http.StatusInternalServerError), status(http.StatusInternalServerError))
	return resendClient(t)
}

func resendClient(t *testing.T) (*alert.Client, *fakeResend) {
	t.Helper()
	resend := &fakeResend{}
	srv := httptest.NewServer(http.HandlerFunc(resend.handler))
	t.Cleanup(srv.Close)
	return alert.NewClient(alert.Config{
		ResendAPIKey: "test-key", FromEmail: "alerts@example.test", ToEmails: []string{"ops@example.test"},
		Endpoint: srv.URL, Environment: "test",
	}, quietLog()), resend
}

// waitFor guards a test against hanging: it is not a sleep, it returns as
// soon as ch delivers or closes.
func waitFor[T any](t *testing.T, ch chan T, what string) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(10 * time.Second):
		t.Fatalf("timed out waiting for %s", what)
	}
}

// The lease invariant: a country whose create, fetch, store, complete or
// dedupe step never returns is stopped by its own deadline, start +
// countryWorkBudget (fetch, store) or start + countryBudget (the rest), while
// the lease renewed at start still holds; until then no second holder can
// take the lease; and the run goes on to the next country.
//
// The deadline is measured from the moment the lease was renewed, and each
// renewal takes a second to return (leaseLock.latency): a country that took
// its start time after the renewal returned would run a second past grant +
// budget, and the test would fail.
func TestCountryLifecycleStaysInsideTheLease(t *testing.T) {
	if !(countryWorkBudget < countryBudget && countryBudget < schedulerLockTTL) {
		t.Fatalf("budgets out of order: work %v, country %v, lease %v", countryWorkBudget, countryBudget, schedulerLockTTL)
	}
	phases := []struct {
		name   string
		stopAt time.Duration
	}{
		{"create", countryBudget},
		{"fetch", countryWorkBudget},
		{"store", countryWorkBudget},
		{"complete", countryBudget},
		{"dedupe", countryBudget},
	}
	for _, ph := range phases {
		t.Run(ph.name, func(t *testing.T) {
			cfg, _, clock := testConfigWithClock()
			repo := &phaseRepo{runLedger: &runLedger{mockRepo: &mockRepo{}}, leaseLock: &leaseLock{clock: clock, latency: time.Second},
				block: ph.name, entered: make(chan string, 1)}
			client, resend := phaseWorld(t, repo)

			var report RunReport
			done := make(chan struct{})
			go func() {
				defer close(done)
				report = RunOnce(context.Background(), repo, client, nil, fixedCountries{countryA, countryB}, cfg)
			}()
			waitFor(t, repo.entered, "the "+ph.name+" phase")
			// grants[0] took the lease for the run; grants[1] renewed it before
			// country A.
			start := repo.leaseLock.grant(1)

			secondHolder := func() bool {
				ok, _ := repo.leaseLock.TryAcquireSchedulerLock(context.Background(), schedulerLockName, "other-replica:1", schedulerLockTTL)
				return ok
			}
			if secondHolder() {
				t.Fatal("a second holder took the lease while the country was working")
			}
			clock.Set(start.Add(ph.stopAt - time.Second))
			select {
			case <-done:
				t.Fatalf("the run ended before the country's deadline (%v)", ph.stopAt)
			default:
			}
			if secondHolder() {
				t.Fatalf("a second holder took the lease at +%v, with the country still working", ph.stopAt-time.Second)
			}
			if exp := repo.leaseLock.expiry(); !start.Add(ph.stopAt).Before(exp) {
				t.Fatalf("the country stops at +%v but its lease expires at +%v", ph.stopAt, exp.Sub(start))
			}

			clock.Set(start.Add(ph.stopAt))
			waitFor(t, done, "the country to stop at its deadline")

			if report.Stopped != "" || len(report.Countries) != 2 || report.Countries[1].Err != nil {
				t.Fatalf("stopped=%q countries=%+v; want both countries attempted and the second to succeed", report.Stopped, report.Countries)
			}
			a := report.Countries[0]
			switch ph.name {
			case "create", "fetch", "store":
				if a.Err == nil || !strings.Contains(a.Err.Error(), "time limit") {
					t.Errorf("country A error = %v, want its time limit", a.Err)
				}
			case "complete":
				if a.Err == nil || !strings.Contains(a.Err.Error(), "could not be updated") {
					t.Errorf("country A error = %v, want the unrecorded completion", a.Err)
				}
			case "dedupe":
				if a.Err != nil || resend.count() != 1 {
					t.Errorf("err=%v emails=%d; want the degraded alert sent once despite the lookup stopping", a.Err, resend.count())
				}
			}
			if ph.name == "fetch" || ph.name == "store" {
				if got := repo.status(1); got != models.RunStatusFailure {
					t.Errorf("country A's run is %q, want failure recorded within the country's budget", got)
				}
			}
			if repo.leaseLock.releases != 1 {
				t.Errorf("lease released %d times, want 1", repo.leaseLock.releases)
			}
		})
	}
}

// quietWorld serves no events and records the EONET requests.
func quietWorld(t *testing.T) (*alert.Client, *fakeResend, *eonetLog) {
	t.Helper()
	log := &eonetLog{}
	eonet := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		log.add(r.URL.Query().Get("bbox"))
		_, _ = fmt.Fprint(w, emptyEventsBody)
	}))
	t.Cleanup(eonet.Close)
	t.Cleanup(installTestServer(t, eonet))
	client, resend := resendClient(t)
	return client, resend, log
}

var (
	countryD = CountryConfig{Code: "DD", Name: "Land D", BBox: [4]float64{5.0, 10.0, 6.0, 11.0}}
	countryE = CountryConfig{Code: "EE", Name: "Land E", BBox: [4]float64{6.0, 11.0, 7.0, 12.0}}
	countryF = CountryConfig{Code: "FF", Name: "Land F", BBox: [4]float64{7.0, 12.0, 8.0, 13.0}}
)

// lastRunsLedger is a runLedger that answers the last completed run per
// country from its own runs, with the scheduler run each completion recorded,
// as GetLastIngestionRunAllCountries does.
type lastRunsLedger struct{ *runLedger }

func (l lastRunsLedger) GetLastIngestionRunAllCountries(context.Context) (map[string]*models.IngestionRun, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := map[string]*models.IngestionRun{}
	for _, r := range l.runs {
		if r.Status != models.RunStatusRunning {
			cp := *r
			if m, ok := l.metrics[r.ID]; ok && !m.SchedulerRunStartedAt.IsZero() {
				batch := m.SchedulerRunStartedAt
				cp.SchedulerRunStartedAt = &batch
			}
			out[r.CountryCode] = &cp
		}
	}
	return out, nil
}

// The run budget: once spent, no country is started; the countries not
// reached are not failures, and the next run starts with exactly them, oldest
// completion first, before the rotated order.
func TestRunStopsStartingCountriesWhenItsBudgetIsSpent(t *testing.T) {
	cfg, _, clock := testConfigWithClock()
	cfg.RunBudget = 30 * time.Minute
	cfg.sleep = func(ctx context.Context, _ time.Duration) error {
		clock.Advance(20 * time.Minute) // each country and its pause take 20 minutes
		return ctx.Err()
	}
	client, resend, log := quietWorld(t)
	ledger := lastRunsLedger{&runLedger{mockRepo: &mockRepo{}}}
	countries := fixedCountries{countryA, countryB, countryC, countryD}
	ran := func(r RunReport) string { return strings.Join(codesOf(countriesOf(r)), ",") }

	first := runAllCountries(context.Background(), ledger, client, countries, cfg, alwaysRenewLease)
	if first.Stopped != "run budget spent" || ran(first) != "AA,BB" || strings.Join(first.NotReached, ",") != "CC,DD" {
		t.Fatalf("stopped=%q ran=%s not reached=%v; want the budget spent at the third country (+40m)",
			first.Stopped, ran(first), first.NotReached)
	}
	if log.count() != 4 || resend.count() != 0 {
		t.Errorf("EONET requests=%d emails=%d; want 4 and no email: a country not reached is not a failure", log.count(), resend.count())
	}

	// Next slot: the rotation would start at BB; CC and DD, which the last run
	// never reached, go first, and the run budget again stops after two.
	clock.Set(slotZero.Add(time.Hour))
	second := runAllCountries(context.Background(), ledger, client, countries, cfg, alwaysRenewLease)
	if ran(second) != "CC,DD" || strings.Join(second.NotReached, ",") != "BB,AA" {
		t.Errorf("second run ran %s, not reached %v; want CC,DD (not reached before) then BB,AA in rotated order",
			ran(second), second.NotReached)
	}

	// Now AA and BB were left out of the latest run: they go first, AA (done
	// earlier) before BB, ahead of CC, which the rotation puts first.
	clock.Set(slotZero.Add(2 * time.Hour))
	third := runAllCountries(context.Background(), ledger, client, countries, cfg, alwaysRenewLease)
	if ran(third) != "AA,BB" {
		t.Errorf("third run ran %s, want AA,BB (not in the latest run, oldest completion first)", ran(third))
	}
}

func countriesOf(r RunReport) []CountryConfig {
	out := make([]CountryConfig, 0, len(r.Countries))
	for _, c := range r.Countries {
		out = append(out, CountryConfig{Code: c.Code})
	}
	return out
}

// staleFirst: the countries the latest scheduler run did not complete (never
// run, last completed in an earlier scheduler run, or with no scheduler run
// recorded) go first, oldest completion first, never run first, ties in the
// given (rotated) order; the others keep their given order. How long ago a country started does not
// matter: AA, done early in the latest run, stays behind them.
func TestStaleFirstPutsCountriesNotReachedFirst(t *testing.T) {
	latest, earlier := slotZero, slotZero.Add(-time.Hour)
	at := func(d time.Duration) *time.Time { t := slotZero.Add(d); return &t }
	last := map[string]*models.IngestionRun{
		"AA": {StartedAt: *at(-50 * time.Minute), CompletedAt: at(-49 * time.Minute), SchedulerRunStartedAt: &latest},
		"BB": {StartedAt: *at(-80 * time.Minute), CompletedAt: at(-79 * time.Minute), SchedulerRunStartedAt: &earlier},
		"DD": {StartedAt: *at(-90 * time.Minute), CompletedAt: at(-89 * time.Minute), SchedulerRunStartedAt: &earlier},
		"EE": {StartedAt: *at(-100 * time.Minute), CompletedAt: at(-99 * time.Minute)}, // before migration 000020
		"FF": {StartedAt: *at(-40 * time.Minute), CompletedAt: at(-39 * time.Minute), SchedulerRunStartedAt: &latest},
	}
	in := []CountryConfig{countryF, countryA, countryB, countryC, countryD, countryE}
	got := strings.Join(codesOf(staleFirst(in, last)), ",")
	if got != "CC,EE,DD,BB,FF,AA" {
		t.Errorf("order = %s, want CC (never run), EE, DD, BB (oldest completion first), then FF,AA as given", got)
	}
	if got := strings.Join(codesOf(staleFirst(in, nil)), ","); got != "FF,AA,BB,CC,DD,EE" {
		t.Errorf("with no runs at all (a fresh database): %s, want the given rotated order", got)
	}
}

// The scheduler starts each run at the first slot after the previous run
// ended, so a run that overran the interval is not followed at once by a
// queued tick (review round 2): it skips the slots it overran.
func TestSchedulerSkipsTheSlotsARunOverran(t *testing.T) {
	clock := newFakeClock(slotZero)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	durations := []time.Duration{10 * time.Minute, 130 * time.Minute, 10 * time.Minute}
	var starts, waits []time.Duration
	cfg := SchedulerConfig{Interval: time.Hour, Run: RunConfig{Log: quietLog()}}
	cfg.Run.now = clock.Now
	cfg.runOnce = func(context.Context) {
		starts = append(starts, clock.Now().Sub(slotZero))
		clock.Advance(durations[len(starts)-1])
		if len(starts) == len(durations) {
			cancel()
		}
	}
	cfg.wait = func(ctx context.Context, d time.Duration) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		waits = append(waits, d)
		clock.Advance(d)
		return nil
	}

	select {
	case <-StartScheduler(ctx, nil, nil, nil, nil, cfg):
	case <-time.After(10 * time.Second): // a hang guard, not a sleep
		t.Fatal("timed out waiting for the scheduler to stop")
	}

	want := []time.Duration{0, time.Hour, 4 * time.Hour}
	if len(starts) != len(want) {
		t.Fatalf("runs started at %v, want %v", starts, want)
	}
	for i := range want {
		if starts[i] != want[i] {
			t.Errorf("run %d started at +%v, want +%v (runs at %v)", i, starts[i], want[i], starts)
		}
	}
	if len(waits) < 2 || waits[1] != 50*time.Minute {
		t.Errorf("waits %v; after the run that ended at +190m the scheduler must wait 50m for the +240m slot, not start at once", waits)
	}
}

// eonetDownWorld answers 500 for the countries in down and 404 for those in
// missing, and no events for the others.
func eonetDownWorld(t *testing.T, down, missing []CountryConfig) (*alert.Client, *fakeResend, *eonetLog) {
	t.Helper()
	codes := map[string]int{}
	for _, c := range down {
		codes[bboxParam(c)] = http.StatusInternalServerError
	}
	for _, c := range missing {
		codes[bboxParam(c)] = http.StatusNotFound
	}
	log := &eonetLog{}
	eonet := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		bbox := r.URL.Query().Get("bbox")
		log.add(bbox)
		if code := codes[bbox]; code != 0 {
			w.WriteHeader(code)
			return
		}
		_, _ = fmt.Fprint(w, emptyEventsBody)
	}))
	t.Cleanup(eonet.Close)
	t.Cleanup(installTestServer(t, eonet))
	t.Cleanup(installInstantSleep(t))
	client, resend := resendClient(t)
	return client, resend, log
}

// The EONET circuit breaker: after INGEST_EONET_BREAKER consecutive countries
// failed upstream the run stops, and its one failure email says so once.
func TestEONETBreakerStopsTheRunAndSaysSoOnce(t *testing.T) {
	all := fixedCountries{countryA, countryB, countryC, countryD, countryE, countryF}

	t.Run("default breaker", func(t *testing.T) {
		cfg, _ := testConfig()
		client, resend, log := eonetDownWorld(t, all, nil)
		report := runAllCountries(context.Background(), &runLedger{mockRepo: &mockRepo{}}, client, all, cfg, alwaysRenewLease)

		if report.Stopped != "EONET unavailable" || len(report.Countries) != DefaultEONETBreaker || strings.Join(report.NotReached, ",") != "FF" {
			t.Fatalf("stopped=%q countries=%d not reached=%v; want the run stopped after %d countries",
				report.Stopped, len(report.Countries), report.NotReached, DefaultEONETBreaker)
		}
		if log.count() != 15 {
			t.Errorf("%d EONET requests, want 15 (five countries x three attempts); none for FF", log.count())
		}
		if resend.count() != 1 {
			t.Fatalf("%d emails, want one failure email", resend.count())
		}
		body := resend.subjects[0]
		if strings.Count(body, "EONET unavailable: 5 consecutive countries") != 2 || !strings.Contains(body, "1 country skipped (FF)") {
			t.Errorf("the failure email does not carry the run-level note once per part (html, text): %s", body)
		}
		if strings.Contains(body, "Country: FF") {
			t.Error("the country not reached is listed as a failure")
		}
	})

	t.Run("a failure of another kind resets the count", func(t *testing.T) {
		cfg, _ := testConfig()
		cfg.EONETBreaker = 2
		five := fixedCountries{countryA, countryB, countryC, countryD, countryE}
		client, _, _ := eonetDownWorld(t, []CountryConfig{countryA, countryC, countryD}, []CountryConfig{countryB})
		report := runAllCountries(context.Background(), &runLedger{mockRepo: &mockRepo{}}, client, five, cfg, alwaysRenewLease)
		if report.Stopped != "EONET unavailable" || len(report.Countries) != 4 || strings.Join(report.NotReached, ",") != "EE" {
			t.Errorf("stopped=%q countries=%d not reached=%v; want the stop after CC and DD, not after AA",
				report.Stopped, len(report.Countries), report.NotReached)
		}
	})

	t.Run("a negative breaker is off", func(t *testing.T) {
		cfg, _ := testConfig()
		cfg.EONETBreaker = -1
		client, _, _ := eonetDownWorld(t, all, nil)
		report := runAllCountries(context.Background(), &runLedger{mockRepo: &mockRepo{}}, client, all, cfg, alwaysRenewLease)
		if report.Stopped != "" || len(report.Countries) != 6 {
			t.Errorf("stopped=%q countries=%d; want every country attempted", report.Stopped, len(report.Countries))
		}
	})
}

// Metrics are written by the completion itself (one statement), with the
// scheduler run every country belonged to.
func TestRunRecordsItsMeasurementWithTheOutcome(t *testing.T) {
	cfg, _ := testConfig()
	client, _, _ := continentWorld(t, countryB)
	ledger := &runLedger{mockRepo: &mockRepo{}}
	report := runAllCountries(context.Background(), ledger, client, fixedCountries{countryA, countryB}, cfg, alwaysRenewLease)

	for i, c := range report.Countries {
		id := int64(i + 1)
		m, ok := ledger.metrics[id]
		if !ok {
			t.Fatalf("%s completed without its metrics", c.Code)
		}
		if !m.SchedulerRunStartedAt.Equal(report.StartedAt) || m.EONETRequests != c.Result.EONETRequests || m.GDACSRequests != c.Result.GDACSRequests {
			t.Errorf("%s metrics %+v, want run start %v and the result's counts (eonet %d, gdacs %d)",
				c.Code, m, report.StartedAt, c.Result.EONETRequests, c.Result.GDACSRequests)
		}
	}
	if m := ledger.metrics[1]; m.EONETRequests != 2 {
		t.Errorf("AA recorded %d EONET requests, want 2 (open and closed)", m.EONETRequests)
	}
	if m := ledger.metrics[2]; m.EONETRequests != 1 {
		t.Errorf("BB, failed on its first request, recorded %d EONET requests, want 1", m.EONETRequests)
	}
}

// slowMarkLedger is a runLedger with the lock whose alert_sent_at write never
// returns before its context ends.
type slowMarkLedger struct {
	*runLedger
	*fakeLock
	marks     atomic.Int32
	markAlive atomic.Bool
}

func (l *slowMarkLedger) MarkIngestionRunsAlerted(ctx context.Context, _ []int64, _ time.Time) error {
	l.marks.Add(1)
	l.markAlive.Store(ctx.Err() == nil)
	<-ctx.Done()
	return ctx.Err()
}

// The shutdown unwind: on SIGTERM the run sends its alerts and releases the
// lease, each step under its own budget, so a mail server that never answers
// the failure email and a database that never records the delivery cannot
// stop the degraded email or the release, and the whole unwind ends within the
// sum of the budgets.
func TestShutdownUnwindFinishesWithinItsBudget(t *testing.T) {
	const step = 100 * time.Millisecond
	cfg, _ := testConfig()
	cfg.sendBudget, cfg.markBudget, cfg.releaseAfter = step, step, step
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var sigterm time.Time
	pauses := 0
	cfg.sleep = func(c context.Context, _ time.Duration) error {
		pauses++
		if pauses == 2 {
			sigterm = time.Now()
			cancel() // SIGTERM during the pause after BB
		}
		return c.Err()
	}
	continentWorld(t, countryA) // AA fails (404), BB is degraded

	var mu sync.Mutex
	var mails []string
	mail := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		mails = append(mails, string(b))
		mu.Unlock()
		if strings.Contains(string(b), "Ingestion failed") {
			<-r.Context().Done() // the failure email never gets an answer
			return
		}
		_, _ = w.Write([]byte(`{"id":"x"}`))
	}))
	t.Cleanup(mail.Close)
	client := alert.NewClient(alert.Config{ResendAPIKey: "test-key", ToEmails: []string{"ops@example.test"}, Endpoint: mail.URL},
		slog.New(slog.NewTextHandler(io.Discard, nil)))
	lock := &fakeLock{answers: []bool{true}}
	repo := &slowMarkLedger{runLedger: &runLedger{mockRepo: &mockRepo{}}, fakeLock: lock}

	report := RunOnce(ctx, repo, client, nil, fixedCountries{countryA, countryB, countryC}, cfg)
	unwind := time.Since(sigterm)

	if report.Stopped != "shutdown" || len(report.Countries) != 2 {
		t.Fatalf("stopped=%q countries=%d; want shutdown after 2", report.Stopped, len(report.Countries))
	}
	mu.Lock()
	defer mu.Unlock()
	if len(mails) != 2 || !strings.Contains(mails[1], "Ingestion degraded for BB") {
		t.Errorf("mail attempts %d; want the failure email then the degraded email, sent despite the first hanging", len(mails))
	}
	if repo.marks.Load() != 1 || !repo.markAlive.Load() {
		t.Errorf("alert_sent_at writes=%d (live context %v); want one batched write with its own budget", repo.marks.Load(), repo.markAlive.Load())
	}
	if lock.releases != 1 || !lock.releaseCtxAlive[0] {
		t.Errorf("releases=%d alive=%v; want the lease released once on a live context", lock.releases, lock.releaseCtxAlive)
	}
	budget := 2*step + step + step
	if unwind < step || unwind > budget+time.Second {
		t.Errorf("unwind took %v; want at least the hung send's budget (%v) and at most the budgets' sum (%v) plus slack", unwind, step, budget)
	}
}

// The production budgets fit: the unwind fits ServerShutdownBudget, which
// fits the API containers' 30 s stop_grace_period, and both deployed compose
// files still set it (Docker's default, 10 s, would SIGKILL mid-unwind).
func TestShutdownBudgetsFitTheContainerGrace(t *testing.T) {
	const containerGrace = 30 * time.Second
	unwind := 2*alertSendBudget + alertMarkBudget + lockReleaseTimeout
	if unwind >= ServerShutdownBudget || ServerShutdownBudget >= containerGrace {
		t.Errorf("unwind %v, server budget %v, grace %v: want unwind < server budget < grace", unwind, ServerShutdownBudget, containerGrace)
	}
	for file, service := range map[string]string{
		"../../../docker-compose.staging.yml": "staging-api",
		"../../../docker-compose.prod.yml":    "prod-api",
	} {
		b, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if got := serviceBlock(string(b), service); !strings.Contains(got, "\n    stop_grace_period: 30s\n") {
			t.Errorf("%s: service %s does not set stop_grace_period: 30s", file, service)
		}
	}
}

// serviceBlock is the text of one top-level service in a compose file: from
// its "  name:" line to the next line indented by exactly two spaces.
func serviceBlock(compose, service string) string {
	lines := strings.Split(strings.ReplaceAll(compose, "\r\n", "\n"), "\n")
	var out []string
	in := false
	for _, l := range lines {
		if in && strings.HasPrefix(l, "  ") && !strings.HasPrefix(l, "   ") {
			break
		}
		if l == "  "+service+":" {
			in = true
		}
		if in {
			out = append(out, l)
		}
	}
	return strings.Join(out, "\n") + "\n"
}

func TestRunConfigFromEnv(t *testing.T) {
	tests := []struct {
		name    string
		env     map[string]string
		slot    time.Duration
		pause   time.Duration
		budget  time.Duration
		breaker int
	}{
		{"defaults", nil, time.Hour, time.Second, 50 * time.Minute, 5},
		{"set", map[string]string{"INGEST_COUNTRY_PAUSE_MS": "2500", "INGEST_RUN_BUDGET": "40m", "INGEST_EONET_BREAKER": "3"},
			time.Hour, 2500 * time.Millisecond, 40 * time.Minute, 3},
		{"no pause, breaker off", map[string]string{"INGEST_COUNTRY_PAUSE_MS": "0", "INGEST_EONET_BREAKER": "-1"},
			time.Hour, 0, 50 * time.Minute, -1},
		{"invalid values fall back", map[string]string{"INGEST_COUNTRY_PAUSE_MS": "-1", "INGEST_RUN_BUDGET": "soon", "INGEST_EONET_BREAKER": "x"},
			time.Hour, time.Second, 50 * time.Minute, 5},
		{"a budget not below the interval is kept (with a warning)", map[string]string{"INGEST_RUN_BUDGET": "90m"},
			time.Hour, time.Second, 90 * time.Minute, 5},
		{"a one-minute interval keeps the default budget", nil, time.Minute, time.Second, 50 * time.Minute, 5},
	}
	for _, tt := range tests {
		cfg := RunConfigFromEnv(func(k string) string { return tt.env[k] }, tt.slot, quietLog())
		if cfg.CountryPause != tt.pause || cfg.RunBudget != tt.budget || cfg.EONETBreaker != tt.breaker || cfg.RotationSlot != tt.slot {
			t.Errorf("%s: pause %v budget %v breaker %d slot %v; want %v %v %d %v", tt.name,
				cfg.CountryPause, cfg.RunBudget, cfg.EONETBreaker, cfg.RotationSlot, tt.pause, tt.budget, tt.breaker, tt.slot)
		}
	}
	if got := (RunConfig{}).MaxDuration(); got != DefaultRunBudget+countryBudget {
		t.Errorf("MaxDuration of the zero config = %v, want the run budget plus one country", got)
	}
}

// The latest scheduler run is the batch of the newest row by id, not the
// greatest batch timestamp (review round 3): a replica whose clock ran ahead
// stamped an older batch later than the run that followed it on another
// replica. AA and CC belong to that following run (higher ids); BB was done
// only by the earlier run, so it is the one not reached.
func TestStaleFirstFindsTheLatestRunByIDNotByClock(t *testing.T) {
	ahead, behind := slotZero.Add(30*time.Minute), slotZero // replica A ran first, its clock 30 min fast
	at := func(d time.Duration) *time.Time { t := slotZero.Add(d); return &t }
	last := map[string]*models.IngestionRun{
		"AA": {ID: 11, StartedAt: *at(70 * time.Minute), CompletedAt: at(71 * time.Minute), SchedulerRunStartedAt: &behind},
		"BB": {ID: 3, StartedAt: *at(40 * time.Minute), CompletedAt: at(41 * time.Minute), SchedulerRunStartedAt: &ahead},
		"CC": {ID: 12, StartedAt: *at(72 * time.Minute), CompletedAt: at(73 * time.Minute), SchedulerRunStartedAt: &behind},
	}
	in := []CountryConfig{countryA, countryB, countryC}
	if got := strings.Join(codesOf(staleFirst(in, last)), ","); got != "BB,AA,CC" {
		t.Errorf("order = %s, want BB (not reached by the latest run) then AA,CC", got)
	}
}

// A shutdown that lands as the wait's timer fires must not start another run
// (review round 3): the scheduler checks ctx after a nil wait.
func TestSchedulerDoesNotRunAfterShutdownWhenTheWaitWins(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	runs := 0
	cfg := SchedulerConfig{Interval: time.Hour, Run: RunConfig{Log: quietLog()}}
	cfg.Run.now = newFakeClock(slotZero).Now
	cfg.runOnce = func(context.Context) {
		runs++
		cancel() // shutdown arrives during the startup run
	}
	cfg.wait = func(context.Context, time.Duration) error { return nil } // the timer won the select

	select {
	case <-StartScheduler(ctx, nil, nil, nil, nil, cfg):
	case <-time.After(10 * time.Second): // a hang guard, not a sleep
		t.Fatal("timed out waiting for the scheduler to stop")
	}
	if runs != 1 {
		t.Errorf("runs = %d, want 1 (the startup run only)", runs)
	}
}
