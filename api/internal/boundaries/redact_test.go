package boundaries

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

// A signed storage URL's parameters, as HDX's S3 redirect carries them. None of
// the names or values may reach the log or boundary_sources.last_error.
//
// The values are deliberately NOT shaped like AWS credentials (no AKIA/ASIA key
// ids, no FwoGZXIvYXdz session-token prefix): secret scanners match those
// shapes and raise alerts on test data. They only need to be distinctive, so a
// leak of any of them into the output is detectable.
var signedParams = [][2]string{
	{"X-Amz-Algorithm", "AWS4-HMAC-SHA256"},
	{"X-Amz-Credential", "fake-credential-not-a-key"},
	{"X-Amz-Security-Token", "fake-session-token-not-a-secret"},
	{"X-Amz-Signature", "deadbeefexamplesignature"},
	{"AWSAccessKeyId", "fake-access-key-id-not-a-key"},
	{"Signature", "TD6277EXAMPLESIG"},
	{"Expires", "1795941115"},
}

func signedQuery() string {
	v := url.Values{}
	for _, p := range signedParams {
		v.Set(p[0], p[1])
	}
	return v.Encode()
}

// TestLoaderFailureTextCarriesNoSignedURL: a download that fails after a
// redirect to a signed URL, by a transport error or by the https-only redirect
// policy, must log and store its failure without the URL's query, fragment or
// userinfo, and the cause must still be matchable with errors.Is/As.
func TestLoaderFailureTextCarriesNoSignedURL(t *testing.T) {
	// A port with nothing listening: the redirect target's dial fails.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	dead := ln.Addr().String()
	_ = ln.Close()

	member := twoStates(t)
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/dial-fails":
			http.Redirect(w, r, "https://leakyuser:leakypass@"+dead+"/xa.zip?"+signedQuery()+"#leakyfragment", http.StatusFound)
		case "/to-http":
			http.Redirect(w, r, "http://leakyuser:leakypass@"+dead+"/xa.zip?"+signedQuery()+"#leakyfragment", http.StatusFound)
		}
	}))
	t.Cleanup(srv.Close)

	for _, tc := range []struct {
		path  string
		cause func(error) bool
	}{
		{"/dial-fails", func(err error) bool {
			var ue *url.Error
			var oe *net.OpError
			return errors.As(err, &ue) && errors.As(err, &oe)
		}},
		{"/to-http", func(err error) bool { return errors.Is(err, ErrInsecureRedirect) }},
	} {
		t.Run(tc.path, func(t *testing.T) {
			hdx := newArchiveServer(t)
			m := parseManifest(t, hdx.entry("XA", srv.URL+tc.path, member))
			store := newFakeStore()
			var logBuf bytes.Buffer
			l := NewLoader(m, store, srv.Client(), hdxConfig(hdx), slog.New(slog.NewJSONHandler(&logBuf, nil)))
			l.sleep = func(ctx context.Context, _ time.Duration) error { return ctx.Err() }

			res, err := l.RunOnce(context.Background(), alwaysRenew)
			if err != nil {
				t.Fatalf("RunOnce: %v", err)
			}
			if len(res.Failed) != 1 {
				t.Fatalf("failed = %v, want [XA]", res.Failed)
			}
			stored := store.sources["XA"].LastError
			if stored == nil || *stored == "" {
				t.Fatal("no failure text stored")
			}
			text := strings.ToLower(logBuf.String() + "\n" + *stored)
			for _, p := range signedParams {
				for _, needle := range []string{p[0], p[1]} {
					if strings.Contains(text, strings.ToLower(needle)) {
						t.Errorf("%q reached the log or last_error: %s", needle, *stored)
					}
				}
			}
			for _, needle := range []string{"leakyuser", "leakypass", "leakyfragment"} {
				if strings.Contains(text, needle) {
					t.Errorf("%q reached the log or last_error: %s", needle, *stored)
				}
			}
			if !strings.Contains(*stored, dead) {
				t.Errorf("stored text lost the host, which is what an operator needs: %s", *stored)
			}

			// The cause survives redaction.
			e, _ := m.Entry("XA")
			_, ferr := l.fetchMember(context.Background(), e)
			if ferr == nil || !tc.cause(ferr) {
				t.Errorf("cause not matchable after redaction: %v", ferr)
			}
			if strings.Contains(strings.ToLower(ferr.Error()), "x-amz") {
				t.Errorf("fetchMember's error text carries the query: %v", ferr)
			}
		})
	}
}

func TestRedactURLsInText(t *testing.T) {
	in := `Get "https://u:p@s3.example.com/a/b.zip?X-Amz-Signature=abc&x=1#frag": dial tcp: no such host; next http://h/x?y=2`
	got := redactURLsInText(in)
	want := `Get "https://s3.example.com/a/b.zip": dial tcp: no such host; next http://h/x`
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	if redactErr(nil) != nil {
		t.Error("redactErr(nil) != nil")
	}
	plain := errors.New("no url here")
	if redactErr(plain) != plain {
		t.Error("an error with nothing to redact should be returned as is")
	}
}
