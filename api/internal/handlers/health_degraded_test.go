package handlers

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"vigilafrica/api/internal/models"
)

// fix-gdacs-degraded-run-status: a GDACS outage must be visible on /health,
// but must NOT make /ready fail — an upstream data provider being down does
// not make this API unable to serve requests.

func healthStatus(t *testing.T, h http.Handler, path string) (int, string) {
	t.Helper()
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
	var body struct {
		Status string `json:"status"`
	}
	if err := json.NewDecoder(w.Body).Decode(&body); err != nil {
		t.Fatalf("decode %s: %v", path, err)
	}
	return w.Code, body.Status
}

func runWith(code string, s models.IngestionRunStatus) *models.IngestionRun {
	return &models.IngestionRun{CountryCode: code, StartedAt: time.Date(2026, 10, 3, 12, 0, 0, 0, time.UTC), Status: s}
}

func TestHealthReportsDegradedRun(t *testing.T) {
	repo := &healthTestRepo{
		last: runWith("GH", models.RunStatusSuccess),
		byCountry: map[string]*models.IngestionRun{
			"NG": runWith("NG", models.RunStatusDegraded),
			"GH": runWith("GH", models.RunStatusSuccess),
		},
	}

	code, status := healthStatus(t, NewHealthHandler("test", repo), "/health")
	if code != http.StatusOK || status != "degraded" {
		t.Errorf("/health = %d %q, want 200 \"degraded\" — a GDACS outage must not read as ok", code, status)
	}

	code, status = healthStatus(t, NewReadinessHandler("test", repo), "/ready")
	if code != http.StatusOK {
		t.Errorf("/ready = %d for a degraded-only state, want 200 — an upstream outage is not unreadiness", code)
	}
	if status != "degraded" {
		t.Errorf("/ready body status = %q, want \"degraded\" (still reported, just not 503)", status)
	}
}

// P2 (feature-continental-coverage task 5.8): one failing country does not
// make /ready answer 503; /health still reports it as degraded.
func TestReadinessToleratesOneFailingCountry(t *testing.T) {
	repo := &healthTestRepo{
		last: runWith("GH", models.RunStatusFailure), // the global last run decides nothing
		byCountry: map[string]*models.IngestionRun{
			"NG": runWith("NG", models.RunStatusDegraded),
			"GH": runWith("GH", models.RunStatusFailure),
		},
	}
	ingested := fakeIngested{codes: []string{"GH", "NG"}}
	if code, status := healthStatus(t, NewReadinessHandler("test", repo).WithIngestedCountries(ingested), "/ready"); code != http.StatusOK || status != "degraded" {
		t.Errorf("/ready = %d %q with one of two countries failed, want 200 \"degraded\"", code, status)
	}
	if code, status := healthStatus(t, NewHealthHandler("test", repo).WithIngestedCountries(ingested), "/health"); code != http.StatusOK || status != "degraded" {
		t.Errorf("/health = %d %q, want 200 \"degraded\" — a failed country must still show", code, status)
	}
}

// P2: /ready answers 503 when every ingested country's last run failed.
func TestReadinessFailsWhenEveryIngestedCountryFailed(t *testing.T) {
	repo := &healthTestRepo{
		last: runWith("NG", models.RunStatusFailure),
		byCountry: map[string]*models.IngestionRun{
			"NG": runWith("NG", models.RunStatusFailure),
			"GH": runWith("GH", models.RunStatusFailure),
			"KE": runWith("KE", models.RunStatusSuccess), // ran once, no longer ingested
		},
	}
	h := NewReadinessHandler("test", repo).WithIngestedCountries(fakeIngested{codes: []string{"GH", "NG"}})
	if code, _ := healthStatus(t, h, "/ready"); code != http.StatusServiceUnavailable {
		t.Errorf("/ready = %d with every ingested country failed, want 503 — a country no longer ingested must not mask it", code)
	}
	// Without the ingested list every country with a run counts: KE succeeded.
	if code, _ := healthStatus(t, NewReadinessHandler("test", repo), "/ready"); code != http.StatusOK {
		t.Errorf("/ready without an ingested list = %d, want 200 (KE succeeded)", code)
	}
}

// P2: a disabled (no longer ingested) country is ignored, even when it is
// the only failure and the global last run.
func TestReadinessIgnoresACountryNoLongerIngested(t *testing.T) {
	repo := &healthTestRepo{
		last: runWith("EH", models.RunStatusFailure),
		byCountry: map[string]*models.IngestionRun{
			"EH": runWith("EH", models.RunStatusFailure),
			"NG": runWith("NG", models.RunStatusSuccess),
		},
	}
	ingested := fakeIngested{codes: []string{"NG"}}
	if code, status := healthStatus(t, NewReadinessHandler("test", repo).WithIngestedCountries(ingested), "/ready"); code != http.StatusOK || status != "ok" {
		t.Errorf("/ready = %d %q, want 200 \"ok\" — the disabled country's failure counted", code, status)
	}
}

// P2: a fresh database (no runs) is ready, and a country that has never run
// does not count as failed.
func TestReadinessWithCountriesNotYetRun(t *testing.T) {
	ingested := fakeIngested{codes: []string{"GH", "KE", "NG"}}
	if code, status := healthStatus(t, NewReadinessHandler("test", &healthTestRepo{}).WithIngestedCountries(ingested), "/ready"); code != http.StatusOK || status != "ok" {
		t.Errorf("fresh database: /ready = %d %q, want 200 \"ok\"", code, status)
	}
	repo := &healthTestRepo{byCountry: map[string]*models.IngestionRun{
		"NG": runWith("NG", models.RunStatusFailure),
		"GH": runWith("GH", models.RunStatusFailure),
	}}
	if code, _ := healthStatus(t, NewReadinessHandler("test", repo).WithIngestedCountries(ingested), "/ready"); code != http.StatusOK {
		t.Errorf("/ready = %d with KE not yet run and the others failed, want 200 — a country with no run is not a failed one", code)
	}
}

// The ingested list unreadable means readiness cannot be verified.
func TestReadinessFailsWhenTheIngestedListIsUnreadable(t *testing.T) {
	repo := &healthTestRepo{byCountry: map[string]*models.IngestionRun{"NG": runWith("NG", models.RunStatusSuccess)}}
	if code, _ := healthStatus(t, NewReadinessHandler("test", repo).WithIngestedCountries(fakeIngested{err: errors.New("db down")}), "/ready"); code != http.StatusServiceUnavailable {
		t.Errorf("/ready = %d with the ingested countries unreadable, want 503", code)
	}
	if code, _ := healthStatus(t, NewHealthHandler("test", repo).WithIngestedCountries(fakeIngested{err: errors.New("db down")}), "/health"); code != http.StatusOK {
		t.Errorf("/health = %d, want 200 (liveness)", code)
	}
}

type fakeIngested struct {
	codes []string
	err   error
}

func (f fakeIngested) IngestedCodes(context.Context) ([]string, error) { return f.codes, f.err }

func TestHealthOkWhenAllSucceed(t *testing.T) {
	repo := &healthTestRepo{
		last:      runWith("NG", models.RunStatusSuccess),
		byCountry: map[string]*models.IngestionRun{"NG": runWith("NG", models.RunStatusSuccess)},
	}
	if code, status := healthStatus(t, NewHealthHandler("test", repo), "/health"); code != http.StatusOK || status != "ok" {
		t.Errorf("/health = %d %q, want 200 \"ok\"", code, status)
	}
}

// erroringHealthRepo simulates an unreachable database.
type erroringHealthRepo struct{ healthTestRepo }

func (erroringHealthRepo) GetLastIngestionRun(context.Context) (*models.IngestionRun, error) {
	return nil, errors.New("connection refused")
}
func (erroringHealthRepo) GetLastIngestionRunAllCountries(context.Context) (map[string]*models.IngestionRun, error) {
	return nil, errors.New("connection refused")
}

func TestReadinessFailsWhenDatabaseUnreachable(t *testing.T) {
	repo := &erroringHealthRepo{}
	if code, _ := healthStatus(t, NewReadinessHandler("test", repo), "/ready"); code != http.StatusServiceUnavailable {
		t.Errorf("/ready = %d with the database unreachable, want 503", code)
	}
	// Liveness must NOT fail: the container healthcheck would restart the API.
	if code, _ := healthStatus(t, NewHealthHandler("test", repo), "/health"); code != http.StatusOK {
		t.Errorf("/health = %d with the database unreachable, want 200 (liveness)", code)
	}
}

// §8.6: the handler logs through the logger it was given, not slog.Default.
func TestHealthLogsThroughItsInjectedLogger(t *testing.T) {
	var buf bytes.Buffer
	log := slog.New(slog.NewTextHandler(&buf, nil))
	repo := &healthTestRepo{byCountry: map[string]*models.IngestionRun{"NG": runWith("NG", models.RunStatusSuccess)}}
	h := NewHealthHandler("test", repo).WithIngestedCountries(fakeIngested{err: errors.New("db down")}).WithLogger(log)
	healthStatus(t, h, "/health")
	if !strings.Contains(buf.String(), "health: failed to read the ingested countries") {
		t.Errorf("the injected logger did not receive the failure; got %q", buf.String())
	}
}
