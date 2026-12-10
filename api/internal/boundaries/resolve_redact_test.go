package boundaries

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// A link package_show returns can carry userinfo, a query and a fragment
// (HDX's own links do not today, but its storage redirects do, and a link is
// whatever the API says). Neither the provenance row nor an error may keep
// them. The values below are plainly fake, not credential-shaped.
const (
	fakeUser     = "bench-user"
	fakePassword = "not-a-real-password"
	fakeSig      = "fake-signature-value"
	fakeFragment = "frag-part"
)

func assertNoLinkSecrets(t *testing.T, what, s string) {
	t.Helper()
	for _, secret := range []string{fakeUser, fakePassword, fakeSig, fakeFragment, "?", "#"} {
		if strings.Contains(s, secret) {
			t.Errorf("%s %q keeps %q", what, s, secret)
		}
	}
}

// TestLoaderStoresTheResolvedLinkRedacted: boundary_sources.archive_url gets
// scheme, host and path only. Fail-proof: storing f.source.URL unredacted
// (loader.go, the load record) fails it.
func TestLoaderStoresTheResolvedLinkRedacted(t *testing.T) {
	srv := newArchiveServer(t)
	member := twoStates(t)
	plain := srv.serve("/dl/xa_admin_boundaries.geojson.zip", zipOf(t, map[string][]byte{"xa_admin1.geojson": member}))
	host := strings.TrimPrefix(srv.URL, "https://")
	link := "https://" + fakeUser + ":" + fakePassword + "@" + host + "/dl/xa_admin_boundaries.geojson.zip?X-Sig=" + fakeSig + "#" + fakeFragment
	store := newFakeStore()
	res, err := newTestLoader(parseManifest(t, srv.entry("XA", link, member)), store, srv).RunOnce(context.Background(), alwaysRenew)
	if err != nil || len(res.Loaded) != 1 {
		t.Fatalf("loaded %v failed %v err %v", res.Loaded, res.Failed, err)
	}
	got := store.records[0].ArchiveURL
	if got != plain {
		t.Errorf("archive_url = %q, want %q", got, plain)
	}
	assertNoLinkSecrets(t, "archive_url", got)
}

// TestResolveHDXInsecureLinkErrorIsRedacted: a non-https link is refused, and
// the error that says so names the link without its userinfo, query or
// fragment. Fail-proof: putting found.URL in the ErrHDXInsecureURL error
// (resolve.go) unredacted fails it. The error is checked as resolveSource
// returns it, before the failure recorder's own redaction.
func TestResolveHDXInsecureLinkErrorIsRedacted(t *testing.T) {
	srv := newArchiveServer(t)
	member := twoStates(t)
	link := "http://" + fakeUser + ":" + fakePassword + "@example.invalid/dl/xa.zip?sig=" + fakeSig + "#" + fakeFragment
	l := newTestLoader(parseManifest(t, srv.entry("XA", link, member)), newFakeStore(), srv)
	e, _ := l.manifest.Entry("XA")
	_, err := l.resolveSource(context.Background(), e)
	if !errors.Is(err, ErrHDXInsecureURL) {
		t.Fatalf("err = %v, want ErrHDXInsecureURL", err)
	}
	if !strings.Contains(err.Error(), "http://example.invalid/dl/xa.zip") {
		t.Errorf("error %q does not name the refused link", err)
	}
	assertNoLinkSecrets(t, "error", err.Error())
}

// TestResolveHDXRefusesAnAnswerOverTheCap: a package_show answer over
// MaxHDXAPIBytes is refused, even one that is valid JSON and would resolve
// (the right resource, then a padded one). Fail-proof: removing the cap's
// LimitReader and length check (resolve.go) resolves the link instead;
// removing only the length check fails on the truncated JSON, which this
// test tells apart by the error text.
func TestResolveHDXRefusesAnAnswerOverTheCap(t *testing.T) {
	const name = "xa_admin_boundaries.geojson.zip"
	body := `{"success": true, "result": {"name": "cod-ab-xa", "resources": [` +
		`{"id": "r1", "name": "` + name + `", "url": "https://h/` + name + `", "last_modified": "2026-12-08T02:06:06.979271"},` +
		`{"id": "pad", "name": "pad.txt", "url": "https://h/pad.txt", "description": "` + strings.Repeat("x", MaxHDXAPIBytes) + `"}]}}`
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(body)) // a failed write shows as a client error
	}))
	t.Cleanup(srv.Close)
	cfg := DefaultConfig()
	cfg.HDXAPIBase = srv.URL
	l := NewLoader(parseManifest(t, hdxEntry("XA", twoStates(t))), newFakeStore(), srv.Client(), cfg, quietLog())
	_, err := l.resolveHDX(context.Background(), "cod-ab-xa", name)
	if !errors.Is(err, ErrHDXBadAnswer) || IsTransient(err) || !strings.Contains(err.Error(), "more than") {
		t.Fatalf("err = %v, want a deterministic ErrHDXBadAnswer naming the cap", err)
	}
}
