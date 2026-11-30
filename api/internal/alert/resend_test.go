package alert

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"vigilafrica/api/internal/models"
)

func TestClientSendIngestFailurePostsToResend(t *testing.T) {
	var payload map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer re_test" {
			t.Fatalf("expected Authorization header, got %q", got)
		}
		if got := r.Header.Get("User-Agent"); got != "VigilAfrica-Alerts/1.0" {
			t.Fatalf("expected User-Agent header, got %q", got)
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Fatalf("decode payload: %v", err)
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	errText := "upstream unavailable"
	client := NewClient(Config{
		ResendAPIKey: "re_test",
		FromEmail:    "alerts@vigilafrica.org",
		ToEmails:     []string{"ops@example.com", "maintainer@example.com"},
		Endpoint:     server.URL,
		Environment:  "staging",
	}, nil)

	err := client.SendIngestFailure(context.Background(), []*models.IngestionRun{{
		ID:            42,
		CountryCode:   "NG",
		StartedAt:     time.Date(2026, 4, 24, 10, 0, 0, 0, time.UTC),
		Status:        models.RunStatusFailure,
		EventsFetched: 3,
		EventsStored:  1,
		Error:         &errText,
	}})
	if err != nil {
		t.Fatalf("SendIngestFailure returned error: %v", err)
	}

	if payload["from"] != "alerts@vigilafrica.org" {
		t.Fatalf("unexpected from: %v", payload["from"])
	}
	subject, _ := payload["subject"].(string)
	if !strings.HasPrefix(subject, "[VigilAfrica:staging] Ingestion failed") {
		t.Fatalf("unexpected subject: %q", subject)
	}
	recipients, ok := payload["to"].([]any)
	if !ok {
		t.Fatalf("expected to payload to be an array, got %T", payload["to"])
	}
	if len(recipients) != 2 || recipients[0] != "ops@example.com" || recipients[1] != "maintainer@example.com" {
		t.Fatalf("unexpected recipients: %#v", recipients)
	}
	if !strings.Contains(payload["html"].(string), "upstream unavailable") {
		t.Fatalf("html body did not contain error: %v", payload["html"])
	}
}

func TestParseRecipientsTrimsAndDropsEmptyEntries(t *testing.T) {
	got := ParseRecipients(" ops@example.com, , maintainer@example.com ,,")
	want := []string{"ops@example.com", "maintainer@example.com"}
	if len(got) != len(want) {
		t.Fatalf("expected %d recipients, got %d: %#v", len(want), len(got), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("recipient %d: expected %q, got %q", i, want[i], got[i])
		}
	}
}

func TestClientNoOpsWhenMissingRecipients(t *testing.T) {
	called := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
	}))
	defer server.Close()

	client := NewClient(Config{ResendAPIKey: "re_test", Endpoint: server.URL}, nil)
	err := client.SendStalenessAlert(context.Background(), time.Now().Add(-3*time.Hour), 2*time.Hour)
	if err != nil {
		t.Fatalf("expected no-op without error, got %v", err)
	}
	if called {
		t.Fatal("expected missing recipients to skip HTTP call")
	}
}

func TestClientNoOpsWhenMissingAPIKey(t *testing.T) {
	called := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
	}))
	defer server.Close()

	client := NewClient(Config{ToEmails: []string{"maintainer@example.com"}, Endpoint: server.URL}, nil)
	err := client.SendStalenessAlert(context.Background(), time.Now().Add(-3*time.Hour), 2*time.Hour)
	if err != nil {
		t.Fatalf("expected no-op without error, got %v", err)
	}
	if called {
		t.Fatal("expected missing API key to skip HTTP call")
	}
}

func TestClientSubjectUsesEnvironmentPrefix(t *testing.T) {
	cases := []struct {
		name        string
		environment string
		wantPrefix  string
	}{
		{name: "staging", environment: "staging", wantPrefix: "[VigilAfrica:staging]"},
		{name: "production", environment: "production", wantPrefix: "[VigilAfrica:production]"},
		{name: "empty defaults to unknown", environment: "", wantPrefix: "[VigilAfrica:unknown]"},
	}

	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			var failureSubject, stalenessSubject string
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var payload map[string]any
				if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
					t.Fatalf("decode payload: %v", err)
				}
				subject, _ := payload["subject"].(string)
				if strings.Contains(subject, "Ingestion failed") {
					failureSubject = subject
				} else {
					stalenessSubject = subject
				}
				w.WriteHeader(http.StatusOK)
			}))
			defer server.Close()

			client := NewClient(Config{
				ResendAPIKey: "re_test",
				ToEmails:     []string{"ops@example.com"},
				Endpoint:     server.URL,
				Environment:  tc.environment,
			}, nil)

			if err := client.SendIngestFailure(context.Background(), []*models.IngestionRun{{
				ID:          1,
				CountryCode: "NG",
				StartedAt:   time.Date(2026, 5, 11, 10, 0, 0, 0, time.UTC),
				Status:      models.RunStatusFailure,
			}}); err != nil {
				t.Fatalf("SendIngestFailure: %v", err)
			}
			if err := client.SendStalenessAlert(context.Background(), time.Now().Add(-3*time.Hour), 2*time.Hour); err != nil {
				t.Fatalf("SendStalenessAlert: %v", err)
			}

			if !strings.HasPrefix(failureSubject, tc.wantPrefix+" ") {
				t.Errorf("failure subject = %q, want prefix %q", failureSubject, tc.wantPrefix)
			}
			if !strings.HasPrefix(stalenessSubject, tc.wantPrefix+" ") {
				t.Errorf("staleness subject = %q, want prefix %q", stalenessSubject, tc.wantPrefix)
			}
		})
	}
}

func TestClientReturnsErrorForResendFailure(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"message":"domain is not verified"}`))
	}))
	defer server.Close()

	client := NewClient(Config{
		ResendAPIKey: "re_test",
		ToEmails:     []string{"maintainer@example.com"},
		Endpoint:     server.URL,
	}, nil)

	err := client.SendStalenessAlert(context.Background(), time.Now().Add(-3*time.Hour), 2*time.Hour)
	if err == nil {
		t.Fatal("expected Resend failure to return an error")
	}
	if !strings.Contains(err.Error(), "domain is not verified") {
		t.Fatalf("expected Resend response body in error, got %v", err)
	}
}

// Task 5.7: one email lists every country of the run, and the subject names
// them without growing without bound.
func TestClientSendIngestFailureListsEveryCountryInOneEmail(t *testing.T) {
	var payloads []map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload map[string]any
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Fatalf("decode payload: %v", err)
		}
		payloads = append(payloads, payload)
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	client := NewClient(Config{ResendAPIKey: "re_test", ToEmails: []string{"ops@example.com"}, Endpoint: server.URL, Environment: "staging"}, nil)

	at := time.Date(2026, 11, 30, 10, 0, 0, 0, time.UTC)
	var runs []*models.IngestionRun
	for i, code := range []string{"NG", "GH", "KE", "ZA", "EG", "MA", "TN", "SN"} {
		msg := "EONET 503 for " + code
		runs = append(runs, &models.IngestionRun{ID: int64(i + 1), CountryCode: code, StartedAt: at, Status: models.RunStatusFailure, Error: &msg})
	}
	if err := client.SendIngestFailure(context.Background(), runs); err != nil {
		t.Fatal(err)
	}
	if len(payloads) != 1 {
		t.Fatalf("%d emails for 8 failed countries, want 1", len(payloads))
	}
	subject := payloads[0]["subject"].(string)
	if !strings.HasPrefix(subject, "[VigilAfrica:staging] Ingestion failed for 8 countries (NG, GH, KE, ZA, EG, MA +2 more)") {
		t.Errorf("subject = %q", subject)
	}
	text := payloads[0]["text"].(string)
	for _, r := range runs {
		if !strings.Contains(text, "Country: "+r.CountryCode) || !strings.Contains(text, *r.Error) {
			t.Errorf("text body does not list %s with its error: %s", r.CountryCode, text)
		}
	}

	// Degraded runs read as degraded, not failed.
	payloads = nil
	runs[0].Status, runs[1].Status = models.RunStatusDegraded, models.RunStatusDegraded
	if err := client.SendIngestFailure(context.Background(), runs[:2]); err != nil {
		t.Fatal(err)
	}
	if s := payloads[0]["subject"].(string); !strings.Contains(s, "Ingestion degraded for 2 countries (NG, GH)") {
		t.Errorf("degraded subject = %q", s)
	}

	// Nothing to send sends nothing.
	payloads = nil
	if err := client.SendIngestFailure(context.Background(), nil); err != nil || len(payloads) != 0 {
		t.Errorf("empty list: err=%v emails=%d, want none", err, len(payloads))
	}
}
