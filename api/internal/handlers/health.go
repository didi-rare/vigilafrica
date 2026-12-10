package handlers

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"time"

	"vigilafrica/api/internal/database"
	"vigilafrica/api/internal/models"
)

// lastIngestionResponse is the nested block in the health response (ADR-011).
type lastIngestionResponse struct {
	CountryCode   string     `json:"country_code,omitempty"`
	Status        string     `json:"status"`
	StartedAt     *time.Time `json:"started_at"`
	CompletedAt   *time.Time `json:"completed_at"`
	EventsFetched *int       `json:"events_fetched"`
	EventsStored  *int       `json:"events_stored"`
	Error         *string    `json:"error"`
}

// HealthResponse is the response body for GET /health.
type HealthResponse struct {
	Status                 string                            `json:"status"`
	Version                string                            `json:"version"`
	LastIngestion          *lastIngestionResponse            `json:"last_ingestion"`
	LastIngestionByCountry map[string]*lastIngestionResponse `json:"last_ingestion_by_country,omitempty"`
	// Boundaries is the boundary loader's state (feature-continental-coverage
	// §2); null when it cannot be read. It never affects /ready: a country whose
	// boundaries failed to load does not stop the API serving the others.
	Boundaries *models.BoundaryStatus `json:"boundaries"`
}

// BoundaryStatusSource supplies the /health `boundaries` object.
// Implemented by boundaries.StatusReporter.
type BoundaryStatusSource interface {
	BoundaryStatus(ctx context.Context) (*models.BoundaryStatus, error)
}

// IngestedCountrySource supplies the countries ingested now: enabled `adm1`
// manifest entries whose ADM1 rows are loaded (feature-continental-coverage
// spec §3). Implemented by boundaries.Coverage.
type IngestedCountrySource interface {
	IngestedCodes(ctx context.Context) ([]string, error)
}

// HealthHandler encapsulates the health check logic.
type HealthHandler struct {
	Version       string
	repo          database.Repository
	boundaries    BoundaryStatusSource
	ingested      IngestedCountrySource
	log           *slog.Logger
	includeErrors bool
	readiness     bool
}

// WithLogger sets the handler's logger (developers-go.md §8.6); without it,
// slog.Default().
func (h *HealthHandler) WithLogger(log *slog.Logger) *HealthHandler {
	h.log = log
	return h
}

func (h *HealthHandler) logger() *slog.Logger {
	if h.log != nil {
		return h.log
	}
	return slog.Default()
}

// WithBoundaryStatus adds the `boundaries` object to the response.
func (h *HealthHandler) WithBoundaryStatus(src BoundaryStatusSource) *HealthHandler {
	h.boundaries = src
	return h
}

// WithIngestedCountries makes the status and readiness decisions consider only
// the countries ingested now, so a country disabled after a failure, or one
// whose boundaries are not loaded, no longer counts. Without it every country
// that has a run counts.
func (h *HealthHandler) WithIngestedCountries(src IngestedCountrySource) *HealthHandler {
	h.ingested = src
	return h
}

// NewHealthHandler creates a new HealthHandler.
// repo may be nil (pre-DB startup), in which case last_ingestion is omitted.
func NewHealthHandler(version string, repo database.Repository) *HealthHandler {
	return &HealthHandler{Version: version, repo: repo}
}

func NewReadinessHandler(version string, repo database.Repository) *HealthHandler {
	return &HealthHandler{Version: version, repo: repo, readiness: true}
}

func runToResponse(run *models.IngestionRun, includeErrors bool) *lastIngestionResponse {
	// Defensive nil-check: all current callers guard with `if run != nil`, but
	// a future caller that forgets would otherwise panic on the dereference
	// below. See chore-post-v11-quality-sweep B3.
	if run == nil {
		return nil
	}
	resp := &lastIngestionResponse{
		CountryCode: run.CountryCode,
		Status:      string(run.Status),
		CompletedAt: run.CompletedAt,
	}
	if includeErrors {
		resp.StartedAt = &run.StartedAt
		resp.EventsFetched = &run.EventsFetched
		resp.EventsStored = &run.EventsStored
		resp.Error = run.Error
	}
	return resp
}

// ServeHTTP implements http.Handler for GET /health and GET /ready.
//
// /health returns status "degraded" if any ingested country's last run failed
// OR was degraded (GDACS unreachable for some polygon events).
//
// /ready answers 503 only when EVERY ingested country's last run failed, or
// when the run telemetry cannot be read (decision P2,
// feature-continental-coverage). At 46 countries one feed hiccup in one
// country must not fail the deploy gate; a failure everywhere, or a database
// it cannot read, still does. A country that has never run does not count as
// failed, so a fresh database is ready. A degraded run never fails readiness:
// an upstream data provider being down does not stop this API serving
// (fix-gdacs-degraded-run-status).
//
// Both decisions use the per-country map only. The global last run
// (`last_ingestion`) is still reported but decides nothing: it is just one
// country's run, and before P2 it could fail readiness for a country that is
// no longer ingested.
func (h *HealthHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")

	resp := HealthResponse{
		Status:  "ok",
		Version: h.Version,
	}
	// queryFailed: the ingestion-run lookups themselves errored, i.e. the database
	// is unreachable. /health stays 200 (it is the liveness probe the container
	// healthcheck uses, and must not restart the API over a DB blip), but /ready
	// must not claim readiness it cannot verify (independent review, PR #280;
	// pre-existing — errors here were only ever logged).
	queryFailed := false
	// Every ingested country's last run failed (and at least one has run).
	allFailed := false

	if h.repo != nil {
		// Global last run: reported for backward compatibility, decides nothing.
		run, err := h.repo.GetLastIngestionRun(r.Context())
		if err != nil {
			queryFailed = true
			h.logger().Error("health: failed to query last ingestion run", "err", err)
		} else if run != nil {
			resp.LastIngestion = runToResponse(run, h.includeErrors)
		}

		// Per-country map: the last completed run of every country that has
		// ever run, ingested now or not.
		byCountry, err := h.repo.GetLastIngestionRunAllCountries(r.Context())
		if err != nil {
			queryFailed = true
			h.logger().Error("health: failed to query per-country runs", "err", err)
		} else if len(byCountry) > 0 {
			resp.LastIngestionByCountry = make(map[string]*lastIngestionResponse, len(byCountry))
			for code, cr := range byCountry {
				resp.LastIngestionByCountry[code] = runToResponse(cr, h.includeErrors)
			}
		}

		// The countries the decisions are made over.
		var considered []string
		if h.ingested != nil {
			codes, err := h.ingested.IngestedCodes(r.Context())
			if err != nil {
				// /ready cannot verify; /health still reports what it has.
				queryFailed = true
				h.logger().Error("health: failed to read the ingested countries", "err", err)
				for code := range byCountry {
					considered = append(considered, code)
				}
			} else {
				considered = codes
			}
		} else {
			for code := range byCountry {
				considered = append(considered, code)
			}
		}

		failed, ran := 0, 0
		for _, code := range considered {
			cr := byCountry[code]
			if cr == nil {
				// Never run: neither failed nor a reason to be degraded.
				continue
			}
			ran++
			switch cr.Status {
			case models.RunStatusFailure:
				failed++
				resp.Status = "degraded"
			case models.RunStatusDegraded:
				resp.Status = "degraded"
			}
		}
		// "Every ingested country's last run failed": a country with no run
		// yet has no failed last run, so it keeps the API ready.
		allFailed = ran > 0 && failed == ran && ran == len(considered)
	}

	// Deliberately outside the readiness decision (spec §2, Observability).
	if h.boundaries != nil {
		if st, err := h.boundaries.BoundaryStatus(r.Context()); err != nil {
			h.logger().Error("health: failed to read boundary status", "err", err)
		} else {
			resp.Boundaries = st
		}
	}

	statusCode := http.StatusOK
	if h.readiness && (allFailed || queryFailed) {
		statusCode = http.StatusServiceUnavailable
	}
	w.WriteHeader(statusCode)

	if err := json.NewEncoder(w).Encode(resp); err != nil {
		h.logger().Error("health: failed to encode response", "err", err)
	}
}

func LiveHandler(version string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		if err := json.NewEncoder(w).Encode(map[string]string{
			"status":  "ok",
			"version": version,
		}); err != nil {
			slog.Error("live: failed to encode response", "err", err)
		}
	}
}
