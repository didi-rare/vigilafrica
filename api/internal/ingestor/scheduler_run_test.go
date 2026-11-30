package ingestor

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"vigilafrica/api/internal/alert"
	"vigilafrica/api/internal/boundaries"
	"vigilafrica/api/internal/database"
	"vigilafrica/api/internal/models"
)

// Tests for the continental run (feature-continental-coverage tasks 5.1–5.7).

// fixedCountries is a CountrySource with a fixed list.
type fixedCountries []CountryConfig

func (f fixedCountries) IngestCountries(context.Context) ([]CountryConfig, error) { return f, nil }

// runScheduledIngest is a one-country run's ingest-and-alert path, exactly as
// runAllCountries files and sends it: record the country, then send the run's
// alerts. The single-country alert tests (scheduler_degraded_test.go) use it.
func runScheduledIngest(ctx context.Context, repo database.Repository, client *alert.Client, country CountryConfig, budget *RunBudget) {
	alerts := &runAlerts{}
	result, err := IngestWithBudget(ctx, repo, country, budget)
	alerts.record(ctx, repo, client, country, result, err)
	alerts.flush(ctx, repo, client)
}

// Countries whose boxes all contain degradedWorld's Cameroon flood polygon
// (4.377–4.828°E, 9.216–9.569°N), told apart by their box in the EONET query.
var (
	countryA = CountryConfig{Code: "AA", Name: "Land A", BBox: [4]float64{2.0, 4.0, 15.0, 14.0}}
	countryB = CountryConfig{Code: "BB", Name: "Land B", BBox: [4]float64{3.0, 8.0, 6.0, 10.0}}
	countryC = CountryConfig{Code: "CC", Name: "Land C", BBox: [4]float64{4.0, 9.0, 5.0, 10.0}}
)

func bboxParam(c CountryConfig) string {
	return fmt.Sprintf("%.4f,%.4f,%.4f,%.4f", c.BBox[0], c.BBox[1], c.BBox[2], c.BBox[3])
}

// continentWorld serves EONET per country: a 404 (a non-retryable failure) for
// the countries in failing, and the polygon flood for the others; GDACS
// answers 500, so a country that gets the flood is degraded. It returns a
// Resend fake and the countries' EONET request log.
func continentWorld(t *testing.T, failing ...CountryConfig) (*alert.Client, *fakeResend, *eonetLog) {
	t.Helper()
	const flood = `{"events":[{"id":"EONET_22248","title":"Flood in Cameroon 1104078",
		"categories":[{"id":"floods"}],
		"sources":[{"id":"GDACS","url":"https://www.gdacs.org/report.aspx?eventtype=FL&eventid=1104078"}],
		"geometry":[{"date":"2026-08-03T20:00:00Z","type":"Polygon","coordinates":[[[4.377,9.216],[4.828,9.216],[4.828,9.569],[4.377,9.569],[4.377,9.216]]]}]}]}`
	fail := map[string]bool{}
	for _, c := range failing {
		fail[bboxParam(c)] = true
	}
	log := &eonetLog{}
	eonet := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		bbox := r.URL.Query().Get("bbox")
		log.add(bbox)
		if fail[bbox] {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if r.URL.Query().Get("status") == "closed" {
			_, _ = fmt.Fprint(w, emptyEventsBody)
			return
		}
		_, _ = fmt.Fprint(w, flood)
	}))
	t.Cleanup(eonet.Close)
	t.Cleanup(installTestServer(t, eonet))
	gdacsStub(t, status(http.StatusInternalServerError), status(http.StatusInternalServerError))

	resend := &fakeResend{}
	srv := httptest.NewServer(http.HandlerFunc(resend.handler))
	t.Cleanup(srv.Close)
	client := alert.NewClient(alert.Config{
		ResendAPIKey: "test-key", FromEmail: "alerts@example.test", ToEmails: []string{"ops@example.test"},
		Endpoint: srv.URL, Environment: "test",
	}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	return client, resend, log
}

// slotZero is a time whose hour slot is divisible by 2 and 3, so rotate keeps
// a two- or three-country list in its given order.
var slotZero = time.Unix(3*3600*1000, 0)

type eonetLog struct {
	mu    sync.Mutex
	boxes []string
}

func (l *eonetLog) add(b string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.boxes = append(l.boxes, b)
}

func (l *eonetLog) count() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.boxes)
}

// testConfig is a run configuration with the clock pinned at slotZero (so a
// run keeps its list's order) and an instant pause that records each call and
// honours cancellation.
func testConfig() (RunConfig, *[]time.Duration) {
	pauses := &[]time.Duration{}
	cfg := RunConfig{CountryPause: 250 * time.Millisecond, RotationSlot: time.Hour}
	cfg.now = func() time.Time { return slotZero }
	cfg.sleep = func(ctx context.Context, d time.Duration) error {
		*pauses = append(*pauses, d)
		return ctx.Err()
	}
	return cfg, pauses
}

func alwaysRenewLease(context.Context) error { return nil }

// Acceptance (task 5.7): a run with several failing countries sends ONE
// failure email listing them all. Before, every failed country sent its own.
func TestRunSendsOneFailureEmailForSeveralFailingCountries(t *testing.T) {
	cfg, _ := testConfig()
	client, resend, _ := continentWorld(t, countryA, countryB, countryC)
	ledger := &runLedger{mockRepo: &mockRepo{}}

	report := runAllCountries(context.Background(), ledger, client, fixedCountries{countryA, countryB, countryC}, cfg, alwaysRenewLease)

	if len(report.Countries) != 3 {
		t.Fatalf("attempted %d countries, want 3 — one failure must not stop the others", len(report.Countries))
	}
	if resend.count() != 1 {
		t.Fatalf("%d emails for three failed countries, want 1", resend.count())
	}
	for _, code := range []string{"AA", "BB", "CC"} {
		if !strings.Contains(resend.subjects[0], "Country: "+code) {
			t.Errorf("the failure email does not list %s", code)
		}
	}
	if !strings.Contains(resend.subjects[0], "Ingestion failed for 3 countries") {
		t.Errorf("subject does not name three failed countries: %s", resend.subjects[0])
	}
}

// Task 5.7: mixed failed and degraded countries send exactly two emails, and
// every degraded country in the degraded email is marked alerted.
func TestRunSendsOneFailedAndOneDegradedEmail(t *testing.T) {
	cfg, _ := testConfig()
	client, resend, _ := continentWorld(t, countryB)
	ledger := &runLedger{mockRepo: &mockRepo{}}

	runAllCountries(context.Background(), ledger, client, fixedCountries{countryA, countryB, countryC}, cfg, alwaysRenewLease)

	if resend.count() != 2 {
		t.Fatalf("%d emails, want 2 (one failure, one degraded)", resend.count())
	}
	var failed, degraded string
	for _, p := range resend.subjects {
		switch {
		case strings.Contains(p, "Ingestion failed for BB"):
			failed = p
		case strings.Contains(p, "Ingestion degraded for 2 countries"):
			degraded = p
		}
	}
	if failed == "" || degraded == "" {
		t.Fatalf("want one failure email for BB and one degraded email for two countries, got %v", resend.subjects)
	}
	if strings.Contains(failed, "Country: AA") || strings.Contains(degraded, "Country: BB") {
		t.Error("a country is in the wrong email")
	}
	for _, r := range ledger.runs {
		switch r.Status {
		case models.RunStatusDegraded:
			if r.AlertSentAt == nil {
				t.Errorf("degraded run %d (%s) was included in a delivered email but not marked alerted", r.ID, r.CountryCode)
			}
		case models.RunStatusFailure:
			if r.AlertSentAt != nil {
				t.Errorf("failed run %d was marked alerted; only degraded streaks are deduplicated", r.ID)
			}
		}
	}

	// Next run: the degraded streaks were delivered, so they carry (no email);
	// the failure emails again, as failures always do.
	runAllCountries(context.Background(), ledger, client, fixedCountries{countryA, countryB, countryC}, cfg, alwaysRenewLease)
	if resend.count() != 3 {
		t.Errorf("after the second run %d emails in total, want 3 — the degraded streaks were re-alerted or the failure was not", resend.count())
	}
}

// Task 5.7: a degraded send that fails marks nothing, so the next run retries
// the whole list.
func TestRunDegradedEmailNotDeliveredIsRetried(t *testing.T) {
	cfg, _ := testConfig()
	client, resend, _ := continentWorld(t)
	ledger := &runLedger{mockRepo: &mockRepo{}}
	resend.fail = true
	runAllCountries(context.Background(), ledger, client, fixedCountries{countryA, countryC}, cfg, alwaysRenewLease)
	for _, r := range ledger.runs {
		if r.AlertSentAt != nil {
			t.Fatalf("run %d marked alerted after a failed send", r.ID)
		}
	}
	resend.fail = false
	runAllCountries(context.Background(), ledger, client, fixedCountries{countryA, countryC}, cfg, alwaysRenewLease)
	if resend.count() != 2 || !strings.Contains(resend.subjects[1], "degraded for 2 countries") {
		t.Errorf("the retry did not resend both countries: %d attempts, %v", resend.count(), resend.subjects)
	}
}

// Task 5.7: a run stopped by shutdown still sends what it found, on a fresh
// context (the run's own context is cancelled by then).
func TestRunStoppedByShutdownStillSendsItsAlerts(t *testing.T) {
	client, resend, log := continentWorld(t, countryA)
	ledger := &runLedger{mockRepo: &mockRepo{}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	cfg, _ := testConfig()
	cfg.sleep = func(ctx context.Context, _ time.Duration) error {
		cancel() // SIGTERM arrives during the pause after the first country
		return ctx.Err()
	}

	report := runAllCountries(ctx, ledger, client, fixedCountries{countryA, countryB, countryC}, cfg, alwaysRenewLease)

	if report.Stopped != "shutdown" || len(report.Countries) != 1 {
		t.Fatalf("stopped=%q after %d countries; want shutdown after 1", report.Stopped, len(report.Countries))
	}
	if log.count() != 1 {
		t.Errorf("%d EONET requests after shutdown began, want only the first country's (1: its 404 ended it)", log.count())
	}
	if resend.count() != 1 || !strings.Contains(resend.subjects[0], "Ingestion failed for AA") {
		t.Errorf("pending failure email after shutdown: %d sent (%v), want 1 for AA", resend.count(), resend.subjects)
	}
}

// A country interrupted by shutdown is not emailed as a failure: a deploy
// would otherwise page every time.
func TestRunDoesNotAlertACountryStoppedByShutdown(t *testing.T) {
	cfg, _ := testConfig()
	resend := &fakeResend{}
	srv := httptest.NewServer(http.HandlerFunc(resend.handler))
	t.Cleanup(srv.Close)
	client := alert.NewClient(alert.Config{ResendAPIKey: "k", ToEmails: []string{"ops@example.test"}, Endpoint: srv.URL}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	ctx, cancel := context.WithCancel(context.Background())
	eonet := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cancel() // SIGTERM while EONET answers
		<-r.Context().Done()
	}))
	t.Cleanup(eonet.Close)
	t.Cleanup(installTestServer(t, eonet))
	t.Cleanup(installInstantSleep(t))

	report := runAllCountries(ctx, &runLedger{mockRepo: &mockRepo{}}, client, fixedCountries{countryA, countryB}, cfg, alwaysRenewLease)
	if report.Stopped != "shutdown" {
		t.Errorf("stopped = %q, want shutdown", report.Stopped)
	}
	if resend.count() != 0 {
		t.Errorf("%d emails for a country stopped by shutdown, want 0", resend.count())
	}
}

// Task 5.4: the lease is renewed before every country, and a failed or
// refused renewal stops the run.
func TestRunRenewsTheLeaseBeforeEveryCountryAndStopsWhenItFails(t *testing.T) {
	cfg, _ := testConfig()
	client, _, log := continentWorld(t)
	calls := 0
	renew := func(context.Context) error {
		calls++
		if calls == 3 {
			return fmt.Errorf("%w: held by another instance", ErrLeaseLost)
		}
		return nil
	}
	report := runAllCountries(context.Background(), &runLedger{mockRepo: &mockRepo{}}, client,
		fixedCountries{countryA, countryB, countryC}, cfg, renew)

	if report.Stopped != "lease lost" {
		t.Errorf("stopped = %q, want lease lost", report.Stopped)
	}
	if len(report.Countries) != 2 || calls != 3 {
		t.Errorf("countries=%d renewals=%d; want 2 countries ingested and the run stopped at the third renewal", len(report.Countries), calls)
	}
	if log.count() != 4 {
		t.Errorf("%d EONET requests, want 4 (two countries x open and closed); nothing after the lease was lost", log.count())
	}
}

// Task 5.4 through the real lease: a renewal refused by the lock stops the
// run inside RunOnce.
func TestRunOnceStopsWhenTheLockRefusesARenewal(t *testing.T) {
	cfg, _ := testConfig()
	client, _, log := continentWorld(t)
	lock := &fakeLock{answers: []bool{true, true, false}} // acquire, renew before A, refused before B
	repo := lockingLedger{runLedger: &runLedger{mockRepo: &mockRepo{}}, fakeLock: lock}

	report := RunOnce(context.Background(), repo, client, nil, fixedCountries{countryA, countryB}, cfg)

	if report.Stopped != "lease lost" || len(report.Countries) != 1 {
		t.Errorf("stopped=%q countries=%d; want lease lost after 1", report.Stopped, len(report.Countries))
	}
	if log.count() != 2 || lock.releases != 1 {
		t.Errorf("EONET requests=%d releases=%d; want 2 and the lease released once", log.count(), lock.releases)
	}
}

// lockingLedger is a runLedger with the scheduler lock.
type lockingLedger struct {
	*runLedger
	*fakeLock
}

// Task 5.3: the pause runs between countries, not before the first or after
// the last.
func TestRunPausesBetweenCountriesOnly(t *testing.T) {
	cfg, pauses := testConfig()
	client, _, _ := continentWorld(t)
	runAllCountries(context.Background(), &runLedger{mockRepo: &mockRepo{}}, client,
		fixedCountries{countryA, countryB, countryC}, cfg, alwaysRenewLease)
	if len(*pauses) != 2 || (*pauses)[0] != cfg.CountryPause || (*pauses)[1] != cfg.CountryPause {
		t.Errorf("pauses = %v, want two of %v", *pauses, cfg.CountryPause)
	}
}

func TestCountryPauseFromEnv(t *testing.T) {
	for v, want := range map[string]time.Duration{
		"":     time.Second,
		"0":    0,
		"2500": 2500 * time.Millisecond,
		"-1":   time.Second,
		"x":    time.Second,
	} {
		got := CountryPauseFromEnv(func(string) string { return v })
		if got != want {
			t.Errorf("INGEST_COUNTRY_PAUSE_MS=%q: %v, want %v", v, got, want)
		}
	}
}

// Task 5.6: the starting country moves one place per slot, and is derived
// from the clock, so a restart does not start at the first country.
func TestRotateStartsOneCountryLaterEachSlot(t *testing.T) {
	countries := []CountryConfig{{Code: "AA"}, {Code: "BB"}, {Code: "CC"}}
	codes := func(cs []CountryConfig) string {
		var out []string
		for _, c := range cs {
			out = append(out, c.Code)
		}
		return strings.Join(out, ",")
	}
	base := slotZero
	tests := []struct {
		at   time.Time
		want string
	}{
		{base, "AA,BB,CC"},
		{base.Add(59 * time.Minute), "AA,BB,CC"},
		{base.Add(time.Hour), "BB,CC,AA"},
		{base.Add(2 * time.Hour), "CC,AA,BB"},
		{base.Add(3 * time.Hour), "AA,BB,CC"},
	}
	for _, tt := range tests {
		if got := codes(rotate(countries, tt.at, time.Hour)); got != tt.want {
			t.Errorf("rotate at +%v = %s, want %s", tt.at.Sub(base), got, tt.want)
		}
	}
	// A one-minute interval (local runs) rotates every minute.
	if got := codes(rotate(countries, base.Add(time.Minute), time.Minute)); got != "BB,CC,AA" {
		t.Errorf("one-minute slot: %s, want BB,CC,AA", got)
	}
	// The input order is not modified.
	if codes(countries) != "AA,BB,CC" {
		t.Error("rotate modified its input")
	}
	if len(rotate(nil, base, time.Hour)) != 0 {
		t.Error("rotating no countries returned some")
	}
}

// The run starts at the rotated country.
func TestRunStartsAtTheRotatedCountry(t *testing.T) {
	cfg, _ := testConfig()
	client, _, log := continentWorld(t)
	cfg.now = func() time.Time { return slotZero.Add(time.Hour) }
	report := runAllCountries(context.Background(), &runLedger{mockRepo: &mockRepo{}}, client,
		fixedCountries{countryA, countryB, countryC}, cfg, alwaysRenewLease)
	if len(report.Countries) != 3 || report.Countries[0].Code != "BB" || log.boxes[0] != bboxParam(countryB) {
		t.Errorf("first country = %v, want BB", report.Countries)
	}
}

// Task 5.5: each country gets a fresh GDACS allowance and deadline. A budget
// already spent by earlier countries must not leave a later country without
// lookups (which would make it degraded on every run).
func TestLateCountryGetsItsOwnGDACSBudget(t *testing.T) {
	degradedWorld(t)                                                       // EONET serves the polygon flood
	gdacsStub(t, status(http.StatusNotFound), status(http.StatusNotFound)) // GDACS answers: a refusal, not an outage
	budget := NewRunBudget()
	budget.requestsLeft = 0                        // spent by the countries before this one
	budget.deadline = time.Now().Add(-time.Minute) // and their deadline has passed

	result, err := IngestWithBudget(context.Background(), &runLedger{mockRepo: &mockRepo{}}, testCountry, budget)
	if err != nil {
		t.Fatal(err)
	}
	if result.Run.Status != models.RunStatusSuccess || result.EventsGeomUpstreamFailed != 0 {
		t.Errorf("status = %s, upstream failures = %d; want success — the country inherited a spent budget",
			result.Run.Status, result.EventsGeomUpstreamFailed)
	}
	if result.GDACSRequests != 1 || result.EONETRequests != 2 {
		t.Errorf("requests: gdacs=%d eonet=%d, want 1 and 2", result.GDACSRequests, result.EONETRequests)
	}
	if budget.requestsLeft != maxGDACSRequestsPerCountry-1 {
		t.Errorf("requests left = %d, want %d", budget.requestsLeft, maxGDACSRequestsPerCountry-1)
	}
}

// Task 5.5: the answer cache stays per run, so an event seen through two
// overlapping boxes is looked up once.
func TestGDACSCacheIsSharedAcrossCountriesInARun(t *testing.T) {
	cfg, _ := testConfig()
	client, _, _ := continentWorld(t)
	var mu sync.Mutex
	gdacsHits := 0
	count := func(w http.ResponseWriter, _ *http.Request) {
		mu.Lock()
		gdacsHits++
		mu.Unlock()
		w.WriteHeader(http.StatusNotFound)
	}
	gdacsStub(t, count, count)
	report := runAllCountries(context.Background(), &runLedger{mockRepo: &mockRepo{}}, client,
		fixedCountries{countryA, countryB}, cfg, alwaysRenewLease)
	if gdacsHits != 1 {
		t.Errorf("%d GDACS requests for one event seen by two countries, want 1 (cached answer)", gdacsHits)
	}
	if report.Countries[1].Result.GDACSRequests != 0 {
		t.Errorf("the second country counted %d GDACS requests for a cache hit, want 0", report.Countries[1].Result.GDACSRequests)
	}
}

// Task 5.5: no country outlives the lease. A country whose EONET request
// hangs is stopped at countryIngestTimeout, recorded as a failure (not left
// 'running'), and the run goes on to the next country.
func TestCountryIsStoppedAtItsTimeLimit(t *testing.T) {
	cfg, _ := testConfig()
	cfg.countryTimeout = 100 * time.Millisecond
	t.Cleanup(installInstantSleep(t))
	eonet := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("bbox") == bboxParam(countryA) {
			<-r.Context().Done() // hangs until the client gives up
			return
		}
		_, _ = fmt.Fprint(w, emptyEventsBody)
	}))
	t.Cleanup(eonet.Close)
	t.Cleanup(installTestServer(t, eonet))
	ledger := &runLedger{mockRepo: &mockRepo{}}

	report := runAllCountries(context.Background(), ledger, nil, fixedCountries{countryA, countryB}, cfg, alwaysRenewLease)

	if len(report.Countries) != 2 {
		t.Fatalf("attempted %d countries, want 2 — a country at its limit must not stop the run", len(report.Countries))
	}
	if got := ledger.status(1); got != models.RunStatusFailure {
		t.Errorf("the timed-out country's run is %q, want failure", got)
	}
	if err := report.Countries[0].Err; err == nil || !strings.Contains(err.Error(), "limit") || !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("error = %v, want the country time limit", err)
	}
	if got := ledger.status(2); got != models.RunStatusSuccess {
		t.Errorf("the next country's run is %q, want success", got)
	}
}

// Task 5.1: the ingested countries are enabled `adm1` manifest entries whose
// ADM1 rows are loaded. A loaded but disabled entry (EH), an outline (BW) and
// an enabled country that never loaded are left out.
func TestManifestCountriesIngestOnlyEnabledCountriesWithLoadedStates(t *testing.T) {
	m, err := boundaries.Embedded()
	if err != nil {
		t.Fatal(err)
	}
	lister := fakeADM1{codes: []string{"BW", "EH", "GH", "NG"}} // BW cannot have ADM1 rows; listed to prove the levels check
	got, err := NewManifestCountries(boundaries.NewCoverage(m, lister)).IngestCountries(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Code != "GH" || got[1].Code != "NG" {
		t.Fatalf("ingested %v, want GH and NG only", got)
	}
	ng, _ := m.Entry("NG")
	if got[1].BBox != ng.BBox() || got[1].Name != ng.Name {
		t.Errorf("NG config %+v does not come from its manifest entry", got[1])
	}

	all := make([]string, 0, len(m.Entries))
	for _, e := range m.Entries {
		all = append(all, e.Code)
	}
	everything, err := NewManifestCountries(boundaries.NewCoverage(m, fakeADM1{codes: all})).IngestCountries(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(everything) != 46 {
		t.Errorf("with every country loaded, %d are ingested; want the 46 enabled adm1 entries", len(everything))
	}

	if _, err := NewManifestCountries(boundaries.NewCoverage(m, fakeADM1{err: errors.New("db down")})).IngestCountries(context.Background()); err == nil {
		t.Error("an unreadable admin_boundaries must be an error, not an empty list")
	}
}

// Task 5.1 through the run: a country with no loaded boundaries gets no EONET
// request at all.
func TestRunDoesNotFetchACountryWithoutLoadedBoundaries(t *testing.T) {
	cfg, _ := testConfig()
	m, err := boundaries.Embedded()
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var boxes []string
	eonet := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		boxes = append(boxes, r.URL.Query().Get("bbox"))
		mu.Unlock()
		_, _ = fmt.Fprint(w, emptyEventsBody)
	}))
	t.Cleanup(eonet.Close)
	t.Cleanup(installTestServer(t, eonet))

	src := NewManifestCountries(boundaries.NewCoverage(m, fakeADM1{codes: []string{"NG"}})) // GH enabled, not loaded
	report := runAllCountries(context.Background(), &runLedger{mockRepo: &mockRepo{}}, nil, src, cfg, alwaysRenewLease)

	gh, _ := m.Entry("GH")
	ghBox := bboxParam(CountryConfig{BBox: gh.BBox()})
	for _, b := range boxes {
		if b == ghBox {
			t.Fatal("GH, which has no loaded boundaries, was fetched from EONET")
		}
	}
	if len(report.Countries) != 1 || report.Countries[0].Code != "NG" {
		t.Errorf("countries = %v, want NG only", report.Countries)
	}
}

// An unreadable country list skips the run rather than guessing.
func TestRunSkipsWhenTheCountryListIsUnreadable(t *testing.T) {
	cfg, _ := testConfig()
	m, _ := boundaries.Embedded()
	src := NewManifestCountries(boundaries.NewCoverage(m, fakeADM1{err: errors.New("db down")}))
	report := runAllCountries(context.Background(), &runLedger{mockRepo: &mockRepo{}}, nil, src, cfg, alwaysRenewLease)
	if report.Stopped != "country list unavailable" || len(report.Countries) != 0 {
		t.Errorf("report = %+v, want a skipped run", report)
	}
}

type fakeADM1 struct {
	codes []string
	err   error
}

func (f fakeADM1) ListADM1CountryCodes(context.Context) ([]string, error) { return f.codes, f.err }
