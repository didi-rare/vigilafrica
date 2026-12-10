package boundaries

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"vigilafrica/api/internal/database"
	"vigilafrica/api/internal/models"
)

// The loader works under the scheduler's lease (5-minute TTL,
// ingestor.schedulerLockTTL; the ingestor imports this package, so the value
// is repeated here). Review of the continental ingestion PR: every phase
// must be bounded below the TTL and start right after a renewal, so a phase
// that hangs stops before the lease could lapse and no second holder can
// take the lease meanwhile. Like ingestor's
// TestCountryLifecycleStaysInsideTheLease, these run on a fake clock with
// fake deadlines (no wall clock, §9.11).
const testLeaseTTL = 5 * time.Minute

// testClock is a settable clock whose deadlines fire when it is moved past
// them.
type testClock struct {
	mu     sync.Mutex
	now    time.Time
	timers []testTimer
}

type testTimer struct {
	at   time.Time
	fire func()
}

func (c *testClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *testClock) Set(t time.Time) {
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

// WithTimeout is context.WithTimeout on this clock; the context's cause is
// context.DeadlineExceeded when it fires, as with a real deadline.
func (c *testClock) WithTimeout(parent context.Context, d time.Duration) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancelCause(parent)
	expire := func() { cancel(context.DeadlineExceeded) }
	c.mu.Lock()
	at := c.now.Add(d)
	if at.After(c.now) {
		c.timers = append(c.timers, testTimer{at: at, fire: expire})
		c.mu.Unlock()
	} else {
		c.mu.Unlock()
		expire()
	}
	return deadlineCtx{ctx}, func() { cancel(context.Canceled) }
}

// deadlineCtx reports context.DeadlineExceeded from Err once its fake
// deadline has fired, as a real deadline's context does, so the code under
// test (and net/http, and contexts derived from it) see a timeout, not a
// cancellation. Deadline is not faked: net.Dialer would read it as real time.
type deadlineCtx struct{ context.Context }

func (c deadlineCtx) Err() error {
	err := c.Context.Err()
	if err != nil && errors.Is(context.Cause(c.Context), context.DeadlineExceeded) {
		return context.DeadlineExceeded
	}
	return err
}

// testLease is the scheduler lock on the fake clock: another holder can take
// it only once it has expired, as in TryAcquireSchedulerLock.
type testLease struct {
	mu     sync.Mutex
	clock  *testClock
	holder string
	until  time.Time
	log    *phaseLog
}

func (l *testLease) acquire(holder string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.clock.Now()
	if l.holder != "" && l.holder != holder && now.Before(l.until) {
		return false
	}
	l.holder, l.until = holder, now.Add(testLeaseTTL)
	return true
}

// renew is the loader's renewLease for holder "loader".
func (l *testLease) renew(context.Context) error {
	if l.log != nil {
		l.log.add("renew")
	}
	if !l.acquire("loader") {
		return errors.New("held by another instance")
	}
	return nil
}

func (l *testLease) expiry() time.Time {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.until
}

// phaseLog records renewals and phase starts in order.
type phaseLog struct {
	mu     sync.Mutex
	events []string
}

func (p *phaseLog) add(e string) {
	if p == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.events = append(p.events, e)
}

func (p *phaseLog) String() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return strings.Join(p.events, " ")
}

// phaseStore is the fake store whose phase `block` never returns until its
// context ends, and which logs every phase it starts.
type phaseStore struct {
	*fakeStore
	block   string
	entered chan string
	log     *phaseLog
	stop    chan struct{} // closed at cleanup, so a phase that never stops cannot hang the test
}

func (s *phaseStore) enter(ctx context.Context, phase string) error {
	s.log.add(phase)
	if phase != s.block {
		return nil
	}
	s.entered <- phase
	select {
	case <-ctx.Done():
	case <-s.stop:
		return fmt.Errorf("%s: never stopped", phase)
	}
	return fmt.Errorf("%s: %w", phase, context.Cause(ctx))
}

func (s *phaseStore) ListBoundarySources(ctx context.Context) (map[string]models.BoundarySource, error) {
	if err := s.enter(ctx, "list"); err != nil {
		return nil, err
	}
	return s.fakeStore.ListBoundarySources(ctx)
}

func (s *phaseStore) RecordBoundaryAttempt(ctx context.Context, code, entrySHA string, at time.Time) error {
	if err := s.enter(ctx, "attempt"); err != nil {
		return err
	}
	return s.fakeStore.RecordBoundaryAttempt(ctx, code, entrySHA, at)
}

func (s *phaseStore) CountUnnamedEventsInBBox(ctx context.Context, b [4]float64) (int, error) {
	if err := s.enter(ctx, "count"); err != nil {
		return 0, err
	}
	return s.fakeStore.CountUnnamedEventsInBBox(ctx, b)
}

func (s *phaseStore) BeginBoundaryLoad(ctx context.Context, d time.Duration) (database.BoundaryLoadTx, error) {
	tx, err := s.fakeStore.BeginBoundaryLoad(ctx, d)
	if err != nil {
		return nil, err
	}
	return &phaseTx{BoundaryLoadTx: tx, store: s}, nil
}

type phaseTx struct {
	database.BoundaryLoadTx
	store *phaseStore
}

func (t *phaseTx) ReplaceBoundaries(ctx context.Context, r models.BoundaryReplacement) (models.BoundaryReplaceResult, error) {
	if err := t.store.enter(ctx, "transaction"); err != nil {
		return models.BoundaryReplaceResult{}, err
	}
	return t.BoundaryLoadTx.ReplaceBoundaries(ctx, r)
}

// phaseWorld is one HDX entry XA served by a fake HDX whose package_show
// ("resolve") or download ("download") phase can block, and a store and
// parser that can block theirs.
func phaseWorld(t *testing.T, block string) (*Loader, *phaseStore, *testLease, *testClock, *phaseLog) {
	t.Helper()
	member := twoStates(t)
	archive := zipOf(t, map[string][]byte{"xa_admin1.geojson": member})
	log := &phaseLog{}
	entered := make(chan string, 1)
	stop := make(chan struct{})
	var hdxURL string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		phase := "download"
		if r.URL.Path == hdxPackageShowPath {
			phase = "resolve"
		}
		log.add(phase)
		if phase == block {
			entered <- phase
			select {
			case <-r.Context().Done():
			case <-stop:
			}
			return
		}
		if phase == "resolve" {
			_, _ = fmt.Fprintf(w, `{"success": true, "result": {"name": "cod-ab-xa", "resources": [`+
				`{"id": "r1", "name": "xa_admin_boundaries.geojson.zip", "url": %q}]}}`, hdxURL+"/xa.zip")
			return
		}
		_, _ = w.Write(archive) // a failed write surfaces as a client-side error
	}))
	t.Cleanup(srv.Close)
	t.Cleanup(func() { close(stop) }) // runs first: release handlers before Close waits for them
	hdxURL = srv.URL

	clock := &testClock{now: time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)}
	lease := &testLease{clock: clock, log: log}
	store := &phaseStore{fakeStore: newFakeStore(), block: block, entered: entered, log: log, stop: stop}
	cfg := DefaultConfig()
	cfg.HDXAPIBase = srv.URL
	l := NewLoader(parseManifest(t, hdxEntry("XA", member)), store, srv.Client(), cfg, slog.New(slog.NewTextHandler(nopWriter{}, nil)))
	l.now = clock.Now
	l.withTimeout = clock.WithTimeout
	l.sleep = func(ctx context.Context, _ time.Duration) error { return ctx.Err() }
	l.parse = func(ctx context.Context, data []byte, e Entry, lg *slog.Logger) ([]models.BoundaryUnit, error) {
		log.add("parse")
		if block == "parse" {
			entered <- "parse"
			select {
			case <-ctx.Done():
			case <-stop:
				return nil, errors.New("parse: never stopped")
			}
			return nil, fmt.Errorf("parse: %w", context.Cause(ctx))
		}
		return parseUnits(ctx, data, e, lg)
	}
	return l, store, lease, clock, log
}

type nopWriter struct{}

func (nopWriter) Write(p []byte) (int, error) { return len(p), nil }

// TestLoaderPhasesStayInsideTheLease blocks each phase of a load in turn with
// a fake that never returns: the phase stops at its own limit, which is
// before the lease renewed just before it could lapse, and until then a
// second holder cannot take the lease. Fail-proof: a phase without a limit
// never stops (the test times out waiting), and one whose limit is past the
// TTL, or that runs on an older renewal, fails the expiry check.
func TestLoaderPhasesStayInsideTheLease(t *testing.T) {
	cfg := DefaultConfig()
	phases := []struct {
		name   string
		budget time.Duration
	}{
		{"list", dbCallTimeout},
		{"attempt", dbCallTimeout},
		{"resolve", HDXAPITimeout},
		{"download", cfg.DownloadTimeout},
		{"parse", ParseTimeout},
		{"transaction", cfg.TxTimeout},
		{"count", unnamedCountTimeout},
	}
	for _, ph := range phases {
		ph := ph
		t.Run(ph.name, func(t *testing.T) {
			if ph.budget >= testLeaseTTL {
				t.Fatalf("%s's limit %v is not under the lease TTL %v", ph.name, ph.budget, testLeaseTTL)
			}
			l, store, lease, clock, _ := phaseWorld(t, ph.name)
			if !lease.acquire("loader") {
				t.Fatal("precondition: the loader holds the lease")
			}
			var (
				res RunResult
				err error
			)
			done := make(chan struct{})
			go func() {
				defer close(done)
				res, err = l.RunOnce(context.Background(), lease.renew)
			}()
			select {
			case <-store.entered:
			case <-time.After(10 * time.Second):
				t.Fatalf("the %s phase was never reached", ph.name)
			}
			start := clock.Now()
			if lease.acquire("other-replica:1") {
				t.Fatal("a second holder took the lease while the phase was working")
			}
			if exp := lease.expiry(); !start.Add(ph.budget).Before(exp) {
				t.Fatalf("the %s phase stops at +%v but the lease renewed before it expires at +%v", ph.name, ph.budget, exp.Sub(start))
			}
			clock.Set(start.Add(ph.budget - time.Second))
			select {
			case <-done:
				t.Fatalf("the run ended before the %s phase's limit (%v)", ph.name, ph.budget)
			default:
			}
			if lease.acquire("other-replica:1") {
				t.Fatalf("a second holder took the lease at +%v, with the %s phase still working", ph.budget-time.Second, ph.name)
			}
			clock.Set(start.Add(ph.budget))
			select {
			case <-done:
			case <-time.After(10 * time.Second):
				t.Fatalf("the %s phase did not stop at its limit (%v)", ph.name, ph.budget)
			}
			switch ph.name {
			case "list":
				if err == nil || errors.Is(err, ErrLeaseRenewal) {
					t.Errorf("err = %v; want the run stopped on the unreadable boundary_sources", err)
				}
			case "count":
				if err != nil || len(res.Loaded) != 1 {
					t.Errorf("loaded %v err %v; a slow count must not fail the country", res.Loaded, err)
				}
			default:
				if err != nil || len(res.Failed) != 1 {
					t.Errorf("failed %v err %v; want XA failed and the run going on", res.Failed, err)
				}
				if src := store.sources["XA"]; !src.FailedTransient {
					t.Errorf("a phase stopped by its time limit was recorded deterministic: %v", src.LastError)
				}
			}
		})
	}
}

// TestLoaderRenewsBeforeEveryPhase: a load renews the lease right before the
// attempt marker, resolving, the download, parsing and the transaction, and
// after the entry. Fail-proof: dropping any of those renewals changes the
// sequence.
func TestLoaderRenewsBeforeEveryPhase(t *testing.T) {
	l, _, lease, _, log := phaseWorld(t, "")
	res, err := l.RunOnce(context.Background(), lease.renew)
	if err != nil || len(res.Loaded) != 1 {
		t.Fatalf("loaded %v err %v", res.Loaded, err)
	}
	want := "renew list renew attempt renew resolve renew download renew parse renew transaction count renew"
	if got := log.String(); got != want {
		t.Errorf("phases:\n got  %s\n want %s", got, want)
	}
}

// TestLoaderPausesOnlyAfterARenewal (review of the HDX re-pin PR): the pause
// between countries comes after the renewal that closes an entry, never
// between its last phase and that renewal. Fail-proof: pausing before the
// renewal logs "count pause renew".
func TestLoaderPausesOnlyAfterARenewal(t *testing.T) {
	l, store, lease, clock, log := phaseWorld(t, "")
	member := twoStates(t)
	m := parseManifest(t, hdxEntry("XA", member), hdxEntry("XB", member))
	xb, _ := m.Entry("XB")
	h, at := xb.Hash(), clock.Now()
	store.sources["XB"] = models.BoundarySource{CountryCode: "XB", EntrySHA256: &h, ReenrichedAt: &at} // loaded: skipped
	l.manifest = m
	l.sleep = func(ctx context.Context, _ time.Duration) error {
		log.add("pause")
		return ctx.Err()
	}
	if res, err := l.RunOnce(context.Background(), lease.renew); err != nil || len(res.Loaded) != 1 {
		t.Fatalf("loaded %v err %v", res.Loaded, err)
	}
	if got := log.String(); !strings.HasSuffix(got, "transaction count renew pause") {
		t.Errorf("phases:\n got  %s\n want it to end \"transaction count renew pause\"", got)
	}
}

// TestLoaderRenewsWhileSkippingEntries: entries that are skipped or deferred
// reach no per-entry renewal, so the lease is renewed on elapsed time.
// Fail-proof: without the elapsed-time renewal the run renews once, at the
// start, and a second holder takes the lease mid-run.
func TestLoaderRenewsWhileSkippingEntries(t *testing.T) {
	member := twoStates(t)
	var entries []map[string]any
	store := newFakeStore()
	for i := 0; i < 26; i++ {
		code := "X" + string(rune('A'+i))
		entries = append(entries, hdxEntry(code, member))
	}
	m := parseManifest(t, entries...)
	clock := &testClock{now: time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)}
	at := clock.Now()
	for _, e := range m.Entries {
		h := e.Hash()
		store.sources[e.Code] = models.BoundarySource{CountryCode: e.Code, EntrySHA256: &h, ReenrichedAt: &at}
	}
	lease := &testLease{clock: clock}
	var renewedAt []time.Time
	renew := func(ctx context.Context) error {
		renewedAt = append(renewedAt, clock.Now())
		return lease.renew(ctx)
	}
	l := NewLoader(m, store, nil, DefaultConfig(), quietLog())
	// Each skip decision takes 20 s of (fake) time: a slow host, a long list.
	l.now = func() time.Time {
		clock.Set(clock.Now().Add(20 * time.Second))
		return clock.Now()
	}
	l.withTimeout = clock.WithTimeout
	lease.acquire("loader")
	res, err := l.RunOnce(context.Background(), renew)
	if err != nil || len(res.Skipped) != 26 {
		t.Fatalf("skipped %v err %v; want all 26 skipped", res.Skipped, err)
	}
	if len(renewedAt) < 3 {
		t.Fatalf("lease renewed %d times over %v of skipping; want it renewed on elapsed time", len(renewedAt), clock.Now().Sub(at))
	}
	for i := 1; i < len(renewedAt); i++ {
		if gap := renewedAt[i].Sub(renewedAt[i-1]); gap > leaseRenewInterval+time.Minute {
			t.Errorf("renewals %d and %d are %v apart; want about every %v", i-1, i, gap, leaseRenewInterval)
		}
	}
	if lease.acquire("other-replica:1") {
		t.Error("a second holder took the lease at the end of a run of skips")
	}
}

// TestParseUnitsStopsWhenItsContextEnds: the real parser checks its deadline
// between features. Fail-proof: an Unmarshal of the whole file ignores it.
func TestParseUnitsStopsWhenItsContextEnds(t *testing.T) {
	member := twoStates(t)
	e, _ := parseManifest(t, hdxEntry("XA", member)).Entry("XA")
	ctx, cancel := context.WithCancelCause(context.Background())
	cancel(context.DeadlineExceeded)
	_, err := parseUnits(ctx, member, e, quietLog())
	if !errors.Is(err, context.DeadlineExceeded) || !IsTransient(&transientError{err: err}) {
		t.Fatalf("err = %v, want the parse stopped by its deadline", err)
	}
	if units, err := parseUnits(context.Background(), member, e, quietLog()); err != nil || len(units) != 2 {
		t.Errorf("parse with time left: %d units, %v", len(units), err)
	}
}
