package alert

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"html/template"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"vigilafrica/api/internal/models"
)

const defaultResendEndpoint = "https://api.resend.com/emails"

// Config holds the runtime email alert settings.
type Config struct {
	ResendAPIKey string
	FromEmail    string
	ToEmails     []string
	Endpoint     string
	// Environment tags alert subjects so staging pages can be told apart from production at a glance.
	// Sourced from APP_ENV in main.go; defaults to "unknown" so missing config is visible, not silent.
	Environment string
}

// Client sends VigilAfrica operational alerts through Resend's HTTP API.
type Client struct {
	cfg        Config
	httpClient *http.Client
	log        *slog.Logger
}

// NewClient creates a Resend-backed alert client. Empty API key or recipient
// intentionally leaves the client enabled as a no-op for local/dev runs.
func NewClient(cfg Config, logger *slog.Logger) *Client {
	if cfg.Endpoint == "" {
		cfg.Endpoint = defaultResendEndpoint
	}
	if cfg.FromEmail == "" {
		cfg.FromEmail = "VigilAfrica Alerts <alerts@vigilafrica.org>"
	}
	if cfg.Environment == "" {
		cfg.Environment = "unknown"
	}
	cfg.ToEmails = cleanRecipients(cfg.ToEmails)
	if logger == nil {
		logger = slog.Default()
	}
	return &Client{
		cfg:        cfg,
		httpClient: &http.Client{Timeout: 10 * time.Second},
		log:        logger,
	}
}

func (c *Client) Enabled() bool {
	return c != nil && c.cfg.ResendAPIKey != "" && len(c.cfg.ToEmails) > 0
}

// Logger exposes the client's injected logger so callers that decide NOT to
// alert can still record why, through the same sink the alerts use (§8.6).
func (c *Client) Logger() *slog.Logger {
	if c == nil || c.log == nil {
		return slog.Default()
	}
	return c.log
}

func ParseRecipients(value string) []string {
	if value == "" {
		return nil
	}
	return cleanRecipients(strings.Split(value, ","))
}

func cleanRecipients(values []string) []string {
	recipients := make([]string, 0, len(values))
	for _, value := range values {
		recipient := strings.TrimSpace(value)
		if recipient == "" {
			continue
		}
		recipients = append(recipients, recipient)
	}
	return recipients
}

// maxSubjectCountries bounds how many country codes an alert subject names;
// the body lists every run.
const maxSubjectCountries = 6

// SendIngestFailure sends ONE email for a list of country runs from the same
// scheduler run (feature-continental-coverage task 5.7): either the failed
// runs or the degraded runs to alert, never both, so a run sends at most two
// emails however many countries it covers. The headline follows the runs'
// status: degraded when every run is degraded, failed otherwise. notes are
// run-level facts shown above the list, for example a run the EONET circuit
// breaker stopped; a failure email may carry notes and no runs.
func (c *Client) SendIngestFailure(ctx context.Context, runs []*models.IngestionRun, notes ...string) error {
	listed := make([]*models.IngestionRun, 0, len(runs))
	for _, r := range runs {
		if r != nil {
			listed = append(listed, r)
		}
	}
	if len(listed) == 0 && len(notes) == 0 {
		return nil
	}

	if !c.Enabled() {
		c.log.Warn("alerting disabled; skipping ingestion failure alert", "countries", len(listed))
		return nil
	}

	degraded := len(notes) == 0
	for _, r := range listed {
		if r.Status != models.RunStatusDegraded {
			degraded = false
		}
	}

	// One template for both outcomes, but they must not read the same: a
	// degraded run DID ingest data, and calling it "failed" would send whoever
	// is on call looking for the wrong problem (fix-gdacs-degraded-run-status).
	headline := "Ingestion failed for the countries below."
	verb := "failed"
	if degraded {
		headline = "Ingestion completed DEGRADED for the countries below: some flood polygons could not be verified against GDACS (unreachable, erroring, rate-limited, a malformed response, or the per-country request budget ran out). New flood areas among them are missing from the map; existing ones keep their last verified outline and may be out of date. Everything else ingested normally. Verification is retried on every run. You should normally get one of these per degraded streak of each country; a duplicate is possible if delivery could not be recorded."
		verb = "degraded"
	}

	type row struct {
		RunID         int64
		CountryCode   string
		StartedAt     string
		CompletedAt   string
		EventsFetched int
		EventsStored  int
		Error         string
	}
	rows := make([]row, 0, len(listed))
	codes := make([]string, 0, len(listed))
	for _, r := range listed {
		rw := row{
			RunID:         r.ID,
			CountryCode:   r.CountryCode,
			StartedAt:     r.StartedAt.Format(time.RFC3339),
			EventsFetched: r.EventsFetched,
			EventsStored:  r.EventsStored,
		}
		if r.CompletedAt != nil {
			rw.CompletedAt = r.CompletedAt.Format(time.RFC3339)
		}
		if r.Error != nil {
			rw.Error = *r.Error
		}
		rows = append(rows, rw)
		codes = append(codes, r.CountryCode)
	}
	data := struct {
		Headline string
		Notes    []string
		Count    int
		Runs     []row
	}{Headline: headline, Notes: notes, Count: len(rows), Runs: rows}

	htmlBody, textBody, err := renderEmail(failureHTMLTemplate, failureTextTemplate, data)
	if err != nil {
		return fmt.Errorf("render failure alert: %w", err)
	}

	what, at := "the run", time.Now().UTC().Format(time.RFC3339)
	if len(rows) > 0 {
		what, at = subjectCountries(codes), rows[0].StartedAt
	}
	subject := fmt.Sprintf("[VigilAfrica:%s] Ingestion %s for %s at %s", c.cfg.Environment, verb, what, at)
	if err := c.sendEmail(ctx, subject, htmlBody, textBody); err != nil {
		return fmt.Errorf("send failure alert: %w", err)
	}
	c.log.Info("failure alert sent", "status", verb, "countries", codes, "recipient_count", len(c.cfg.ToEmails))
	return nil
}

// subjectCountries names the countries in a subject: "NG", "3 countries (NG,
// GH, KE)", or the first maxSubjectCountries and how many more.
func subjectCountries(codes []string) string {
	if len(codes) == 1 {
		return codes[0]
	}
	shown := codes
	more := ""
	if len(codes) > maxSubjectCountries {
		shown = codes[:maxSubjectCountries]
		more = fmt.Sprintf(" +%d more", len(codes)-maxSubjectCountries)
	}
	return fmt.Sprintf("%d countries (%s%s)", len(codes), strings.Join(shown, ", "), more)
}

func (c *Client) SendStalenessAlert(ctx context.Context, lastSuccessAt time.Time, threshold time.Duration) error {
	if !c.Enabled() {
		c.log.Warn("alerting disabled; skipping staleness alert")
		return nil
	}

	hoursStale := int(time.Since(lastSuccessAt).Hours())
	data := struct {
		LastSuccessAt string
		HoursStale    int
		Threshold     string
	}{
		LastSuccessAt: lastSuccessAt.Format(time.RFC3339),
		HoursStale:    hoursStale,
		Threshold:     threshold.String(),
	}

	htmlBody, textBody, err := renderEmail(stalenessHTMLTemplate, stalenessTextTemplate, data)
	if err != nil {
		return fmt.Errorf("render staleness alert: %w", err)
	}

	subject := fmt.Sprintf("[VigilAfrica:%s] No successful ingestion in %d hours", c.cfg.Environment, hoursStale)
	if err := c.sendEmail(ctx, subject, htmlBody, textBody); err != nil {
		return fmt.Errorf("send staleness alert: %w", err)
	}
	c.log.Warn("staleness alert sent", "last_success_at", data.LastSuccessAt, "hours_stale", hoursStale, "recipient_count", len(c.cfg.ToEmails))
	return nil
}

// Send dispatches a pre-rendered email through Resend using the client's
// configured From/To recipients. It is the generic primitive behind the typed
// alert helpers (SendIngestFailure, SendStalenessAlert); callers that build
// their own subject + body — e.g. the daily flood digest, which runs on a
// second client configured with DIGEST_TO — use it directly. A disabled client
// (no API key or no recipients) is a logged no-op, mirroring the typed helpers,
// so local/dev and CI never send mail.
func (c *Client) Send(ctx context.Context, subject, htmlBody, textBody string) error {
	if !c.Enabled() {
		c.log.Warn("email disabled; skipping send", "subject", subject)
		return nil
	}
	if err := c.sendEmail(ctx, subject, htmlBody, textBody); err != nil {
		return fmt.Errorf("send email: %w", err)
	}
	return nil
}

func (c *Client) sendEmail(ctx context.Context, subject, htmlBody, textBody string) error {
	payload := map[string]any{
		"from":    c.cfg.FromEmail,
		"to":      c.cfg.ToEmails,
		"subject": subject,
		"html":    htmlBody,
		"text":    textBody,
	}

	data, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("marshal email payload: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.cfg.Endpoint, bytes.NewReader(data))
	if err != nil {
		return fmt.Errorf("build resend request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+c.cfg.ResendAPIKey)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "VigilAfrica-Alerts/1.0")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("resend request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		if len(body) == 0 {
			return fmt.Errorf("resend returned status %d", resp.StatusCode)
		}
		return fmt.Errorf("resend returned status %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return nil
}

func renderEmail(htmlTmpl, textTmpl string, data any) (string, string, error) {
	var htmlBody strings.Builder
	if err := template.Must(template.New("html").Parse(htmlTmpl)).Execute(&htmlBody, data); err != nil {
		return "", "", err
	}

	var textBody strings.Builder
	if err := template.Must(template.New("text").Parse(textTmpl)).Execute(&textBody, data); err != nil {
		return "", "", err
	}
	return htmlBody.String(), textBody.String(), nil
}

const failureHTMLTemplate = `<p>{{.Headline}}</p>
{{range .Notes}}<p><strong>{{.}}</strong></p>
{{end}}<p><strong>Countries:</strong> {{.Count}}</p>
{{range .Runs}}<ul>
<li><strong>Country:</strong> {{.CountryCode}}</li>
<li><strong>Run ID:</strong> {{.RunID}}</li>
<li><strong>Started:</strong> {{.StartedAt}}</li>
<li><strong>Completed:</strong> {{.CompletedAt}}</li>
<li><strong>Events fetched:</strong> {{.EventsFetched}}</li>
<li><strong>Events stored:</strong> {{.EventsStored}}</li>
<li><strong>Error:</strong> {{.Error}}</li>
</ul>
{{end}}<p>Check the API logs and ingestion_runs table on the VPS.</p>`

const failureTextTemplate = `{{.Headline}}
{{range .Notes}}{{.}}
{{end}}Countries: {{.Count}}
{{range .Runs}}
Country: {{.CountryCode}}
Run ID: {{.RunID}}
Started: {{.StartedAt}}
Completed: {{.CompletedAt}}
Events fetched: {{.EventsFetched}}
Events stored: {{.EventsStored}}
Error: {{.Error}}
{{end}}`

const stalenessHTMLTemplate = `<p>The VigilAfrica ingestion system may be stalled.</p>
<ul>
<li><strong>Last successful run:</strong> {{.LastSuccessAt}}</li>
<li><strong>Hours since last success:</strong> {{.HoursStale}}</li>
<li><strong>Threshold:</strong> {{.Threshold}}</li>
</ul>
<p>Check the scheduler, outbound EONET access, and API logs.</p>`

const stalenessTextTemplate = `The VigilAfrica ingestion system may be stalled.
Last successful run: {{.LastSuccessAt}}
Hours since last success: {{.HoursStale}}
Threshold: {{.Threshold}}`
