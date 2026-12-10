package boundaries

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// Decided 2026-12-10 (amending P7): an HDX entry's download link is resolved
// at load time from its dataset and resource name; member_sha256 still pins
// the content. These tests drive the resolution through the loader and a fake
// HDX API (no network, §9.11).

// TestLoaderFollowsAResourceThatHDXReplaced: a refresh that gives the zip a
// new resource id (a new link) but the same ADM1 member needs no manifest
// change. Fail-proof: a loader that downloads a link pinned at the first run
// gets the old link's 404 on the second.
func TestLoaderFollowsAResourceThatHDXReplaced(t *testing.T) {
	srv := newArchiveServer(t)
	member := twoStates(t)
	oldURL := srv.serve("/dataset/x/resource/r1/download/xa_admin_boundaries.geojson.zip",
		zipOf(t, map[string][]byte{"xa_admin1.geojson": member, "xa_admin1_em.geojson": []byte("{}")}))
	e := srv.entry("XA", oldURL, member)
	store := newFakeStore()
	if res, err := newTestLoader(parseManifest(t, e), store, srv).RunOnce(context.Background(), alwaysRenew); err != nil || len(res.Loaded) != 1 {
		t.Fatalf("first load: %+v %v", res, err)
	}
	if rec := store.sources["XA"]; rec.EntrySHA256 == nil {
		t.Fatal("first load not recorded")
	}

	// HDX refreshes: the old resource is gone (404), a new one of the same
	// name holds a zip without the _em members and the same ADM1 file.
	srv.mu.Lock()
	delete(srv.bodies, "/dataset/x/resource/r1/download/xa_admin_boundaries.geojson.zip")
	srv.mu.Unlock()
	newURL := srv.serve("/dataset/x/resource/r2/download/xa_admin_boundaries.geojson.zip",
		zipOf(t, map[string][]byte{"xa_admin1.geojson": member}))
	srv.publish("cod-ab-xa", testResource{ID: "r2", Name: "xa_admin_boundaries.geojson.zip", URL: newURL, LastModified: "2026-12-08T02:06:06.979271"})

	// The same entry on a fresh database: nothing in the manifest changed.
	store2 := newFakeStore()
	res, err := newTestLoader(parseManifest(t, e), store2, srv).RunOnce(context.Background(), alwaysRenew)
	if err != nil || len(res.Loaded) != 1 {
		t.Fatalf("after the refresh: loaded %v failed %v err %v; want the new link followed", res.Loaded, res.Failed, err)
	}
	if srv.hitCount("/dataset/x/resource/r2/download/xa_admin_boundaries.geojson.zip") != 1 {
		t.Error("the new resource's link was not downloaded")
	}
	rec := store2.records[0]
	if rec.HDXResourceID == nil || *rec.HDXResourceID != "r2" || rec.ArchiveURL != newURL {
		t.Errorf("provenance = resource %v, link %q; want r2 and %s", rec.HDXResourceID, rec.ArchiveURL, newURL)
	}
	want := time.Date(2026, 12, 8, 2, 6, 6, 979271000, time.UTC)
	if rec.HDXResourceLastModified == nil || !rec.HDXResourceLastModified.Equal(want) {
		t.Errorf("last_modified = %v, want %v", rec.HDXResourceLastModified, want)
	}
}

// TestLoaderContentChangeStillFailsLoudly: a new resource whose ADM1 member
// differs is a checksum failure (P7), deterministic, after one package_show.
func TestLoaderContentChangeStillFailsLoudly(t *testing.T) {
	srv := newArchiveServer(t)
	member := twoStates(t)
	changed := fixtureFC(t, unit{"Alpha", "XA.001", square(50, -30, 0.5)}, unit{"Beta", "XA.002", square(50.5, -30, 0.5)})
	url := srv.serve("/new.zip", zipOf(t, map[string][]byte{"xa_admin1.geojson": changed}))
	e := srv.entry("XA", url, member) // the manifest still pins the old member
	store := newFakeStore()
	res, err := newTestLoader(parseManifest(t, e), store, srv).RunOnce(context.Background(), alwaysRenew)
	if err != nil || len(res.Failed) != 1 {
		t.Fatalf("failed %v err %v; want XA failed", res.Failed, err)
	}
	src := store.sources["XA"]
	if src.LastError == nil || !strings.Contains(*src.LastError, "checksum mismatch") || src.FailedTransient {
		t.Errorf("failure %v transient=%v; want a deterministic checksum mismatch", src.LastError, src.FailedTransient)
	}
	if srv.apiHitCount() != 1 {
		t.Errorf("package_show called %d times, want once per entry", srv.apiHitCount())
	}
}

// TestResolveHDXClassifiesFailures: what the API answers decides the retry
// window. Fail-proof: each row fails if its classification is swapped.
func TestResolveHDXClassifiesFailures(t *testing.T) {
	type answer struct {
		status int
		body   string
	}
	ok := func(resources string) answer {
		return answer{200, `{"success": true, "result": {"name": "cod-ab-xa", "resources": [` + resources + `]}}`}
	}
	res := func(id, name, url string) string {
		return `{"id": "` + id + `", "name": "` + name + `", "url": "` + url + `", "last_modified": "2026-12-08T02:06:06.979271"}`
	}
	const name = "xa_admin_boundaries.geojson.zip"
	tests := []struct {
		label     string
		answer    answer
		want      error // nil: resolves
		transient bool
	}{
		{"resolves", ok(res("r1", "xa.xlsx", "https://h/x.xlsx") + "," + res("r2", name, "https://h/r2/"+name)), nil, false},
		{"HTTP 503", answer{503, ""}, nil, true},
		{"HTTP 502", answer{502, ""}, nil, true},
		{"HTTP 429", answer{429, ""}, nil, true},
		{"HTTP 408", answer{408, ""}, nil, true},
		{"HTTP 202 while HDX prepares", answer{202, ""}, nil, true},
		{"dataset not found", answer{404, `{"success": false, "error": {"message": "Not found"}}`}, ErrHDXDatasetNotFound, false},
		{"answer for another dataset", answer{200, `{"success": true, "result": {"name": "cod-ab-xb", "resources": [` + res("r", name, "https://h/"+name) + `]}}`}, ErrHDXDatasetNotFound, false},
		{"resource not found", ok(res("r1", "xa_admin_boundaries.shp.zip", "https://h/a.zip")), ErrHDXResourceNotFound, false},
		{"name differs only in case", ok(res("r1", strings.ToUpper(name), "https://h/a.zip")), ErrHDXResourceNotFound, false},
		{"two resources of that name", ok(res("r1", name, "https://h/1.zip") + "," + res("r2", name, "https://h/2.zip")), ErrHDXResourceAmbiguous, false},
		{"http link", ok(res("r1", name, "http://h/"+name)), ErrHDXInsecureURL, false},
		{"relative link", ok(res("r1", name, "/dataset/x/"+name)), ErrHDXInsecureURL, false},
		{"success false", answer{200, `{"success": false}`}, ErrHDXBadAnswer, false},
		{"not JSON: a maintenance or CDN page", answer{200, `<html>maintenance</html>`}, nil, true},
		{"HTTP 403", answer{403, ""}, nil, true},
		{"JSON of the wrong shape", answer{200, `{"success": true, "result": []}`}, ErrHDXBadAnswer, false},
		{"answer over the cap", answer{200, `{"success": true, "pad": "` + strings.Repeat("x", MaxHDXAPIBytes) + `"}`}, ErrHDXBadAnswer, false},
	}
	for _, tt := range tests {
		tt := tt
		t.Run(tt.label, func(t *testing.T) {
			srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != hdxPackageShowPath || r.URL.Query().Get("id") != "cod-ab-xa" {
					t.Errorf("request %s, want package_show?id=cod-ab-xa", r.URL)
				}
				w.WriteHeader(tt.answer.status)
				_, _ = w.Write([]byte(tt.answer.body)) // a failed write shows as a client error
			}))
			t.Cleanup(srv.Close)
			cfg := DefaultConfig()
			cfg.HDXAPIBase = srv.URL
			l := NewLoader(parseManifest(t, hdxEntry("XA", twoStates(t))), newFakeStore(), srv.Client(), cfg, quietLog())
			got, err := l.resolveHDX(context.Background(), "cod-ab-xa", name)
			switch {
			case tt.want == nil && !tt.transient:
				if err != nil {
					t.Fatalf("err = %v, want the link", err)
				}
				if got.URL != "https://h/r2/"+name || got.ResourceID != "r2" || got.LastModified == nil {
					t.Errorf("resolved %+v; want r2's link and last_modified", got)
				}
			case tt.transient:
				if err == nil || !IsTransient(err) {
					t.Errorf("err = %v, want a transient failure", err)
				}
			default:
				if !errors.Is(err, tt.want) || IsTransient(err) {
					t.Errorf("err = %v (transient %v), want deterministic %v", err, IsTransient(err), tt.want)
				}
				if !strings.Contains(err.Error(), "cod-ab-xa") {
					t.Errorf("error %q does not name the dataset", err)
				}
			}
		})
	}
}

// TestResolveHDXTimeoutIsTransient: an API that never answers is cut off
// (in the loader by HDXAPITimeout, the resolve phase's own bound; here by the
// test's short deadline) and retried soon, as a transient failure.
func TestResolveHDXTimeoutIsTransient(t *testing.T) {
	block := make(chan struct{})
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-block:
		case <-r.Context().Done():
		}
	}))
	t.Cleanup(func() { close(block); srv.Close() })
	cfg := DefaultConfig()
	cfg.HDXAPIBase = srv.URL
	l := NewLoader(parseManifest(t, hdxEntry("XA", twoStates(t))), newFakeStore(), srv.Client(), cfg, quietLog())
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	_, err := l.resolveHDX(ctx, "cod-ab-xa", "xa_admin_boundaries.geojson.zip")
	if err == nil || !IsTransient(err) {
		t.Errorf("err = %v, want a transient timeout", err)
	}
}

// TestResolveHDXRefusesAPlainHTTPAPIBase: the API base itself must be https.
func TestResolveHDXRefusesAPlainHTTPAPIBase(t *testing.T) {
	cfg := DefaultConfig()
	cfg.HDXAPIBase = "http://data.humdata.org"
	l := NewLoader(parseManifest(t, hdxEntry("XA", twoStates(t))), newFakeStore(), nil, cfg, quietLog())
	if _, err := l.resolveHDX(context.Background(), "cod-ab-xa", "x.zip"); !errors.Is(err, ErrHDXBadAnswer) {
		t.Errorf("err = %v, want the http API base refused", err)
	}
	if DefaultConfig().HDXAPIBase != "https://data.humdata.org" {
		t.Errorf("default API base = %q", DefaultConfig().HDXAPIBase)
	}
}

// TestLoaderRecordsAResolutionFailure: a dataset HDX no longer has fails the
// country deterministically (no download), and the other countries load.
func TestLoaderRecordsAResolutionFailure(t *testing.T) {
	srv := newArchiveServer(t)
	member := twoStates(t)
	good := srv.serve("/xb.zip", zipOf(t, map[string][]byte{"xb_admin1.geojson": member}))
	gone := hdxEntry("XA", member) // never published: package_show answers 404
	store := newFakeStore()
	res, err := newTestLoader(parseManifest(t, gone, srv.entry("XB", good, member)), store, srv).RunOnce(context.Background(), alwaysRenew)
	if err != nil || strings.Join(res.Failed, ",") != "XA" || strings.Join(res.Loaded, ",") != "XB" {
		t.Fatalf("failed %v loaded %v err %v; want XA failed, XB loaded", res.Failed, res.Loaded, err)
	}
	src := store.sources["XA"]
	if src.FailedTransient || src.LastError == nil || !strings.Contains(*src.LastError, "HDX dataset not found") ||
		!strings.Contains(*src.LastError, "cod-ab-xa") {
		t.Errorf("XA failure %v transient=%v; want a deterministic 'HDX dataset not found' naming cod-ab-xa", src.LastError, src.FailedTransient)
	}
}

// TestLoaderRefusesAnOverrideThatMatchesNoUnit: the member is pinned, so an
// override key that names no unit is a manifest error, not a warning.
// Fail-proof: with the check back to a warning the entry loads.
func TestLoaderRefusesAnOverrideThatMatchesNoUnit(t *testing.T) {
	srv := newArchiveServer(t)
	member := twoStates(t)
	url := srv.serve("/xa.zip", zipOf(t, map[string][]byte{"xa_admin1.geojson": member}))
	e := srv.entry("XA", url, member)
	e["name_overrides"] = map[string]string{"Beta": "Beta Fixed", "Nothern Gamma": "Northern Gamma"}
	store := newFakeStore()
	res, err := newTestLoader(parseManifest(t, e), store, srv).RunOnce(context.Background(), alwaysRenew)
	if err != nil || len(res.Failed) != 1 || store.begun != 0 {
		t.Fatalf("failed %v begun %d err %v; want XA failed before any write", res.Failed, store.begun, err)
	}
	if msg := store.sources["XA"].LastError; msg == nil || !strings.Contains(*msg, "Nothern Gamma") || store.sources["XA"].FailedTransient {
		t.Errorf("last_error %v; want a deterministic failure naming the unused override", msg)
	}
}
