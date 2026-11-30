package boundaries

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"sync"
	"syscall"
	"testing"
	"time"

	"vigilafrica/api/internal/models"
)

// Task 5.1 note (review of the loader PR): once a country that never loaded is
// not ingested, a transient download failure must not hold it back for the
// whole BOUNDARY_RETRY_HOURS. Transient failures wait
// BOUNDARY_TRANSIENT_RETRY_MINUTES; deterministic ones keep the long window.

func quietLog() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

func TestIsTransientClassifiesLoadFailures(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want bool
	}{
		{"timeout", &transientError{err: fmt.Errorf("download: %w", context.DeadlineExceeded)}, true},
		{"5xx", &transientError{err: errors.New("download boundary archive: HTTP 503")}, true},
		{"wrapped and redacted", redactErr(fmt.Errorf("load: %w", &transientError{err: errors.New("x https://a.example/c?sig=1")})), true},
		{"checksum", fmt.Errorf("%w: x", ErrChecksumMismatch), false},
		{"size", fmt.Errorf("%w: x", ErrArchiveTooLarge), false},
		{"parse", fmt.Errorf("%w: x", ErrBadGeoJSON), false},
		{"no features", ErrNoFeatures, false},
		{"database", errors.New("failed to commit boundary load: deadline exceeded"), false},
	}
	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			if got := IsTransient(tt.err); got != tt.want {
				t.Errorf("IsTransient(%v) = %v, want %v", tt.err, got, tt.want)
			}
		})
	}

	dnsErr := &net.DNSError{Err: "no such host", Name: "data.example", IsNotFound: true}
	reset := &net.OpError{Op: "read", Net: "tcp", Err: syscall.ECONNRESET}
	netTests := []struct {
		name string
		err  error
		want bool
	}{
		{"dns", fmt.Errorf("download: %w", dnsErr), true},
		{"connection reset", fmt.Errorf("download: %w", reset), true},
		{"deadline", fmt.Errorf("download: %w", context.DeadlineExceeded), true},
		{"insecure redirect", fmt.Errorf("download: %w", ErrInsecureRedirect), false},
		{"other", errors.New("x509: certificate signed by unknown authority"), false},
	}
	for _, tt := range netTests {
		tt := tt
		t.Run("network/"+tt.name, func(t *testing.T) {
			if got := transientNetworkError(tt.err); got != tt.want {
				t.Errorf("transientNetworkError(%v) = %v, want %v", tt.err, got, tt.want)
			}
		})
	}
	for code, want := range map[int]bool{500: true, 502: true, 503: true, 504: true, 429: true, 408: true, 202: true, 404: false, 403: false, 410: false} {
		if got := transientStatus(code); got != want {
			t.Errorf("transientStatus(%d) = %v, want %v", code, got, want)
		}
	}
}

// statusServer answers every request with the current status (200 serves body).
type statusServer struct {
	*httptest.Server
	mu     sync.Mutex
	status int
	body   []byte
	hits   int
}

func newStatusServer(t *testing.T, body []byte) *statusServer {
	t.Helper()
	s := &statusServer{status: http.StatusOK, body: body}
	s.Server = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.hits++
		if s.status != http.StatusOK {
			w.WriteHeader(s.status)
			return
		}
		_, _ = w.Write(s.body)
	}))
	t.Cleanup(s.Close)
	return s
}

func (s *statusServer) set(code int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.status = code
}

func (s *statusServer) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.hits
}

func TestLoaderRetriesATransientFailureAfterTheShortWindow(t *testing.T) {
	member := twoStates(t)
	srv := newStatusServer(t, zipOf(t, map[string][]byte{"xa_admin1.geojson": member}))
	srv.set(http.StatusServiceUnavailable)
	store := newFakeStore()
	m := parseManifest(t, entryFor("XA", srv.URL+"/xa.zip", member))
	l := NewLoader(m, store, srv.Client(), DefaultConfig(), quietLog())
	l.sleep = func(ctx context.Context, _ time.Duration) error { return ctx.Err() }
	now := time.Date(2026, 11, 30, 9, 0, 0, 0, time.UTC)
	l.now = func() time.Time { return now }

	if _, err := l.RunOnce(context.Background(), alwaysRenew); err != nil {
		t.Fatal(err)
	}
	if src := store.sources["XA"]; src.FailedEntrySHA256 == nil || !src.FailedTransient {
		t.Fatalf("an HTTP 503 was recorded as %+v; want a transient failure", src)
	}

	now = now.Add(59 * time.Minute)
	res, err := l.RunOnce(context.Background(), alwaysRenew)
	if err != nil {
		t.Fatal(err)
	}
	if srv.count() != 1 || len(res.Deferred) != 1 {
		t.Fatalf("inside the transient window: downloads=%d deferred=%v; want no download", srv.count(), res.Deferred)
	}

	srv.set(http.StatusOK)
	now = now.Add(2 * time.Minute) // 61 minutes after the failure: well inside 24 h
	res, err = l.RunOnce(context.Background(), alwaysRenew)
	if err != nil {
		t.Fatal(err)
	}
	if srv.count() != 2 || len(res.Loaded) != 1 {
		t.Errorf("after the transient window: downloads=%d loaded=%v; want the entry retried and loaded", srv.count(), res.Loaded)
	}
}

func TestLoaderKeepsTheLongWindowForDeterministicFailures(t *testing.T) {
	member := twoStates(t)
	srv := newStatusServer(t, zipOf(t, map[string][]byte{"xa_admin1.geojson": member}))
	e := entryFor("XA", srv.URL+"/xa.zip", member)
	e["member_sha256"] = sha([]byte("stale checksum")) // P7: a checksum mismatch
	store := newFakeStore()
	l := NewLoader(parseManifest(t, e), store, srv.Client(), DefaultConfig(), quietLog())
	l.sleep = func(ctx context.Context, _ time.Duration) error { return ctx.Err() }
	now := time.Date(2026, 11, 30, 9, 0, 0, 0, time.UTC)
	l.now = func() time.Time { return now }

	if _, err := l.RunOnce(context.Background(), alwaysRenew); err != nil {
		t.Fatal(err)
	}
	if src := store.sources["XA"]; src.FailedEntrySHA256 == nil || src.FailedTransient {
		t.Fatalf("a checksum mismatch was recorded as %+v; want a deterministic failure", src)
	}
	now = now.Add(2 * time.Hour) // past the transient window, inside 24 h
	res, err := l.RunOnce(context.Background(), alwaysRenew)
	if err != nil {
		t.Fatal(err)
	}
	if srv.count() != 1 || len(res.Deferred) != 1 {
		t.Errorf("a checksum failure was retried after 2 h: downloads=%d deferred=%v; want it held for BOUNDARY_RETRY_HOURS",
			srv.count(), res.Deferred)
	}
}

// A connection that drops is transient, through the real HTTP client.
func TestLoaderRecordsAConnectionFailureAsTransient(t *testing.T) {
	member := twoStates(t)
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hj, ok := w.(http.Hijacker)
		if !ok {
			t.Error("no hijacker")
			return
		}
		conn, _, err := hj.Hijack()
		if err == nil {
			_ = conn.Close() // drop the connection without an answer
		}
	}))
	t.Cleanup(srv.Close)
	store := newFakeStore()
	l := NewLoader(parseManifest(t, entryFor("XA", srv.URL+"/xa.zip", member)), store, srv.Client(), DefaultConfig(), quietLog())
	l.sleep = func(ctx context.Context, _ time.Duration) error { return ctx.Err() }
	if _, err := l.RunOnce(context.Background(), alwaysRenew); err != nil {
		t.Fatal(err)
	}
	src := store.sources["XA"]
	if src.FailedEntrySHA256 == nil || !src.FailedTransient {
		msg := ""
		if src.LastError != nil {
			msg = *src.LastError
		}
		t.Errorf("a dropped connection was recorded as transient=%v (error %q); want a transient failure", src.FailedTransient, msg)
	}
}

// The crash-loop guard's failure stays deterministic, even when the failure
// before it was transient: a process that died on a country (most likely an
// OOM kill) would die on it again within the hour.
func TestLoaderCrashGuardFailureKeepsTheLongWindow(t *testing.T) {
	member := twoStates(t)
	srv := newStatusServer(t, zipOf(t, map[string][]byte{"xa_admin1.geojson": member}))
	m := parseManifest(t, entryFor("XA", srv.URL+"/xa.zip", member))
	e, _ := m.Entry("XA")
	store := newFakeStore()
	started := time.Date(2026, 11, 30, 9, 0, 0, 0, time.UTC)
	h := e.Hash()
	store.sources["XA"] = models.BoundarySource{
		CountryCode: "XA", FailedEntrySHA256: &h, FailedAt: &started, FailedTransient: true,
		AttemptEntrySHA256: &h, AttemptStartedAt: &started,
	}
	l := NewLoader(m, store, srv.Client(), DefaultConfig(), quietLog())
	l.now = func() time.Time { return started.Add(2 * time.Hour) }
	if _, err := l.RunOnce(context.Background(), alwaysRenew); err != nil {
		t.Fatal(err)
	}
	if srv.count() != 0 {
		t.Errorf("an entry whose attempt did not finish was downloaded again after 2 h")
	}
	if store.sources["XA"].FailedTransient {
		t.Error("the crash-loop guard recorded a transient failure")
	}
}
