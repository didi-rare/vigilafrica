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

	"github.com/jackc/pgx/v5/pgconn"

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
	for code, want := range map[int]bool{500: true, 502: true, 503: true, 504: true, 429: true, 408: true, 202: true, 403: true, 404: false, 410: false} {
		if got := transientStatus(code); got != want {
			t.Errorf("transientStatus(%d) = %v, want %v", code, got, want)
		}
	}
}

// TestDownloadStatusClassification (review of the HDX re-pin PR): a 403 is
// a blocked or expired request, transient for any link; a 404 on a link
// package_show resolved moments earlier means HDX replaced the resource in
// between, so the next run resolves the new one (transient); a fixed link's
// 404 is a file that is gone (deterministic). Fail-proof: with 403 out of
// transientStatus, or without the resolved-404 rule, a row fails.
func TestDownloadStatusClassification(t *testing.T) {
	member := twoStates(t)
	tests := []struct {
		name      string
		hdx       bool
		status    int
		transient bool
	}{
		{"HDX link 403", true, http.StatusForbidden, true},
		{"HDX link 404 after resolving", true, http.StatusNotFound, true},
		{"HDX link 410", true, http.StatusGone, false},
		{"fixed link 403", false, http.StatusForbidden, true},
		{"fixed link 404", false, http.StatusNotFound, false},
	}
	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			srv := newStatusServer(t, nil)
			srv.set(tt.status)
			hdx := newArchiveServer(t)
			var e map[string]any
			if tt.hdx {
				e = hdx.entry("XA", srv.URL+"/xa.zip", member)
			} else {
				e = validEntry()
				e["levels"], e["source"], e["vintage"], e["enabled"] = "adm0", "geoboundaries", "2015", false
				e["archive_url"] = srv.URL + "/xa.geojson"
				for _, k := range []string{"hdx_dataset", "hdx_resource", "member", "name_field", "pcode_field"} {
					delete(e, k)
				}
			}
			store := newFakeStore()
			l := NewLoader(parseManifest(t, e), store, srv.Client(), hdxConfig(hdx), quietLog())
			l.sleep = func(ctx context.Context, _ time.Duration) error { return ctx.Err() }
			if _, err := l.RunOnce(context.Background(), alwaysRenew); err != nil {
				t.Fatal(err)
			}
			src := store.sources["XA"]
			if src.FailedEntrySHA256 == nil || src.FailedTransient != tt.transient {
				t.Errorf("HTTP %d recorded as %+v; want transient=%v", tt.status, src, tt.transient)
			}
		})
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
	hdx := newArchiveServer(t)
	m := parseManifest(t, hdx.entry("XA", srv.URL+"/xa.zip", member))
	l := NewLoader(m, store, srv.Client(), hdxConfig(hdx), quietLog())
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
	hdx := newArchiveServer(t)
	e := hdx.entry("XA", srv.URL+"/xa.zip", member)
	e["member_sha256"] = sha([]byte("stale checksum")) // P7: a checksum mismatch
	store := newFakeStore()
	l := NewLoader(parseManifest(t, e), store, srv.Client(), hdxConfig(hdx), quietLog())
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
	hdx := newArchiveServer(t)
	l := NewLoader(parseManifest(t, hdx.entry("XA", srv.URL+"/xa.zip", member)), store, srv.Client(), hdxConfig(hdx), quietLog())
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
	hdx := newArchiveServer(t)
	m := parseManifest(t, hdx.entry("XA", srv.URL+"/xa.zip", member))
	e, _ := m.Entry("XA")
	store := newFakeStore()
	started := time.Date(2026, 11, 30, 9, 0, 0, 0, time.UTC)
	h := e.Hash()
	store.sources["XA"] = models.BoundarySource{
		CountryCode: "XA", FailedEntrySHA256: &h, FailedAt: &started, FailedTransient: true,
		AttemptEntrySHA256: &h, AttemptStartedAt: &started,
	}
	l := NewLoader(m, store, srv.Client(), hdxConfig(hdx), quietLog())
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

// A body cut off mid-download — the server promised more bytes than it sent,
// then closed — is the connection's fault, not the file's: transient. Driven
// through fetchMember and the real HTTP client.
func TestFetchMemberTreatsATruncatedBodyAsTransient(t *testing.T) {
	member := twoStates(t)
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hj, ok := w.(http.Hijacker)
		if !ok {
			t.Error("no hijacker")
			return
		}
		conn, buf, err := hj.Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		defer conn.Close()
		_, _ = buf.WriteString("HTTP/1.1 200 OK\r\nContent-Type: application/zip\r\nContent-Length: 4096\r\n\r\n")
		_, _ = buf.WriteString("PK\x03\x04 and then the connection drops")
		_ = buf.Flush()
	}))
	t.Cleanup(srv.Close)
	hdx := newArchiveServer(t)
	m := parseManifest(t, hdx.entry("XA", srv.URL+"/xa.zip", member))
	e, ok := m.Entry("XA")
	if !ok {
		t.Fatal("no XA entry")
	}
	l := NewLoader(m, newFakeStore(), srv.Client(), hdxConfig(hdx), quietLog())

	_, err := l.fetchMember(context.Background(), e)
	if err == nil || !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("fetchMember error = %v, want the truncated body (unexpected EOF)", err)
	}
	if !IsTransient(err) {
		t.Errorf("a truncated body is classified deterministic: %v", err)
	}
}

// Database errors from the boundary transaction (review of the continental
// ingestion PR): serialization failures, deadlocks, statement timeouts,
// connection exceptions, a server shutting down, connect failures and network
// errors are transient; constraint and data errors are deterministic.
func TestTransientDBErrorClassifiesDatabaseFailures(t *testing.T) {
	pg := func(code string) error { return fmt.Errorf("commit boundary load: %w", &pgconn.PgError{Code: code}) }
	tests := []struct {
		name string
		err  error
		want bool
	}{
		{"serialization failure", pg("40001"), true},
		{"deadlock", pg("40P01"), true},
		{"statement timeout", pg("57014"), true},
		{"connection failure", pg("08006"), true},
		{"connection does not exist", pg("08003"), true},
		{"admin shutdown", pg("57P01"), true},
		{"crash shutdown", pg("57P02"), true},
		{"cannot connect now", pg("57P03"), true},
		{"unique violation", pg("23505"), false},
		{"foreign key violation", pg("23503"), false},
		{"not null violation", pg("23502"), false},
		{"check violation", pg("23514"), false},
		{"invalid geometry (data exception)", pg("22023"), false},
		{"numeric out of range", pg("22003"), false},
		{"undefined table", pg("42P01"), false},
		{"connect failed", fmt.Errorf("begin: %w", &pgconn.ConnectError{}), true},
		{"transaction deadline", fmt.Errorf("commit: %w", context.DeadlineExceeded), true},
		{"connection reset", fmt.Errorf("replace: %w", &net.OpError{Op: "read", Net: "tcp", Err: syscall.ECONNRESET}), true},
		{"other", errors.New("boundary unit has no geometry"), false},
	}
	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			if got := transientDBError(tt.err); got != tt.want {
				t.Errorf("transientDBError(%v) = %v, want %v", tt.err, got, tt.want)
			}
			if got := IsTransient(dbFailure(tt.err)); got != tt.want {
				t.Errorf("IsTransient(dbFailure(%v)) = %v, want %v", tt.err, got, tt.want)
			}
		})
	}
}

// Through the loader: a deadlock at commit is recorded transient, a
// constraint violation deterministic.
func TestLoaderRecordsADatabaseFailureByItsKind(t *testing.T) {
	for _, tt := range []struct {
		code string
		want bool
	}{{"40P01", true}, {"23505", false}} {
		tt := tt
		t.Run(tt.code, func(t *testing.T) {
			member := twoStates(t)
			srv := newStatusServer(t, zipOf(t, map[string][]byte{"xa_admin1.geojson": member}))
			store := newFakeStore()
			store.commitErr = &pgconn.PgError{Code: tt.code, Message: "injected"}
			hdx := newArchiveServer(t)
			l := NewLoader(parseManifest(t, hdx.entry("XA", srv.URL+"/xa.zip", member)), store, srv.Client(), hdxConfig(hdx), quietLog())
			l.sleep = func(ctx context.Context, _ time.Duration) error { return ctx.Err() }
			if _, err := l.RunOnce(context.Background(), alwaysRenew); err != nil {
				t.Fatal(err)
			}
			src := store.sources["XA"]
			if src.FailedEntrySHA256 == nil || src.FailedTransient != tt.want {
				t.Errorf("SQLSTATE %s recorded as failed=%v transient=%v; want transient=%v",
					tt.code, src.FailedEntrySHA256 != nil, src.FailedTransient, tt.want)
			}
		})
	}
}
