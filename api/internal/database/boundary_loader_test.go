//go:build integration

package database_test

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"vigilafrica/api/internal/boundaries"
	"vigilafrica/api/internal/database"
	"vigilafrica/api/internal/models"
)

// Integration tests for the boundary loader (feature-continental-coverage
// task 3.6) against real PostGIS, through the real repository.
//
// Isolation: the fixture country is 'XB', drawn in the Indian Ocean south of
// Madagascar (lon 50-51, lat -30..-29) where no migration loads a boundary.
// Every event carries a source_id prefixed BND_. Each test cleans both up.

const (
	migration000017Up   = "../../db/migrations/000017_boundary_sources.up.sql"
	migration000017Down = "../../db/migrations/000017_boundary_sources.down.sql"
	migration000018Up   = "../../db/migrations/000018_boundary_vintage_text.up.sql"
	migration000018Down = "../../db/migrations/000018_boundary_vintage_text.down.sql"
	migration000019Up   = "../../db/migrations/000019_boundary_failure_transient.up.sql"
	migration000019Down = "../../db/migrations/000019_boundary_failure_transient.down.sql"
	migration000021Up   = "../../db/migrations/000021_boundary_sources_hdx_resource.up.sql"
	migration000021Down = "../../db/migrations/000021_boundary_sources_hdx_resource.down.sql"
	migration000022Up   = "../../db/migrations/000022_enrichment_stable_tie_break.up.sql"
	migration000022Down = "../../db/migrations/000022_enrichment_stable_tie_break.down.sql"
)

func bndCleanup(t *testing.T, ctx context.Context, conn *pgx.Conn) {
	t.Helper()
	clean := func() {
		for _, q := range []string{
			`DELETE FROM events WHERE source_id LIKE 'BND\_%'`,
			`DELETE FROM admin_boundaries WHERE country_code = 'XB'`,
			`DELETE FROM boundary_sources WHERE country_code = 'XB'`,
		} {
			if _, err := conn.Exec(ctx, q); err != nil {
				t.Logf("cleanup %q: %v", q, err)
			}
		}
	}
	clean()
	t.Cleanup(clean)
}

func bndPolygon(ring [][2]float64) map[string]any {
	coords := make([][]float64, len(ring))
	for i, p := range ring {
		coords[i] = []float64{p[0], p[1]}
	}
	return map[string]any{"type": "Polygon", "coordinates": [][][]float64{coords}}
}

func bndSquare(lon, lat, size float64) map[string]any {
	return bndPolygon([][2]float64{{lon, lat}, {lon + size, lat}, {lon + size, lat + size}, {lon, lat + size}, {lon, lat}})
}

// bndMember is the fixture ADM1 file: two squares and a self-intersecting
// "bowtie" ring that only ST_MakeValid can turn into polygons.
func bndMember(t *testing.T) []byte {
	t.Helper()
	feat := func(name, pcode string, g map[string]any) map[string]any {
		return map[string]any{"type": "Feature", "properties": map[string]any{"adm1_name": name, "adm1_pcode": pcode}, "geometry": g}
	}
	bowtie := bndPolygon([][2]float64{{50, -29.5}, {50.5, -29.0}, {50.5, -29.5}, {50, -29.0}, {50, -29.5}})
	b, err := json.Marshal(map[string]any{
		"type": "FeatureCollection",
		"features": []any{
			feat("Alpha", "XB01", bndSquare(50, -30, 0.5)),
			feat("Beta", "XB02", bndSquare(50.5, -30, 0.5)),
			feat("Gamma", "XB03", bowtie),
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

type bndServer struct {
	*httptest.Server
	mu   sync.Mutex
	hits int
}

func newBndServer(t *testing.T, member []byte) *bndServer {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, data := range map[string][]byte{"xbx_admin1.geojson": member, "xbx_admin1_em.geojson": []byte("{}")} {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	archive := buf.Bytes()
	s := &bndServer{}
	s.Server = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Also HDX's package_show: the loader resolves the download link of
		// cod-ab-xbx's zip resource here before downloading it.
		if r.URL.Path == "/api/3/action/package_show" {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "result": map[string]any{ // a failed write shows up as a load failure
				"name": r.URL.Query().Get("id"),
				"resources": []any{map[string]any{
					"id": "res-xbx", "name": "xbx_admin_boundaries.geojson.zip", "last_modified": "2026-12-08T02:06:06.979271",
					"url": s.URL + "/dataset/xbx/resource/res-xbx/download/xbx_admin_boundaries.geojson.zip",
				}},
			}})
			return
		}
		s.mu.Lock()
		s.hits++
		s.mu.Unlock()
		_, _ = w.Write(archive) // a failed write shows up as a load failure
	}))
	t.Cleanup(s.Close)
	return s
}

func (s *bndServer) hitCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.hits
}

func bndManifest(t *testing.T, member []byte, overrides map[string]string) *boundaries.Manifest {
	t.Helper()
	sum := sha256.Sum256(member)
	entry := map[string]any{
		"code": "XB", "name": "Land XB", "levels": "adm1", "source": "hdx-cod-ab", "enabled": true,
		"hdx_dataset": "cod-ab-xbx", "hdx_resource": "xbx_admin_boundaries.geojson.zip", "member": "xbx_admin1.geojson",
		"member_sha256": hex.EncodeToString(sum[:]), "vintage": "2025-10-30", "license": "cc-by-igo", "attribution": "Test dataset. Licence: CC BY-IGO 3.0.",
		"name_field": "adm1_name", "pcode_field": "adm1_pcode", "name_overrides": overrides,
		"bbox": []float64{49.9, -30.1, 51.1, -28.9},
	}
	b, err := json.Marshal(map[string]any{"schema_version": 1, "countries": []any{entry}})
	if err != nil {
		t.Fatal(err)
	}
	m, err := boundaries.Parse(b)
	if err != nil {
		t.Fatalf("fixture manifest: %v", err)
	}
	return m
}

func bndLoader(t *testing.T, m *boundaries.Manifest, store database.BoundaryRepository, srv *bndServer) *boundaries.Loader {
	t.Helper()
	cfg := boundaries.DefaultConfig()
	cfg.CountryPause = 0
	cfg.HDXAPIBase = srv.URL
	return boundaries.NewLoader(m, store, srv.Client(), cfg, slog.New(slog.NewTextHandler(io.Discard, nil)))
}

func noRenew(context.Context) error { return nil }

func bndRepo(t *testing.T) database.BoundaryRepository {
	t.Helper()
	repo, ok := testRepo.(database.BoundaryRepository)
	if !ok {
		t.Fatal("the repository does not implement BoundaryRepository")
	}
	return repo
}

type bndLabels struct{ state, country *string }

func bndEventLabels(t *testing.T, ctx context.Context, conn *pgx.Conn, sourceID string) bndLabels {
	t.Helper()
	var l bndLabels
	if err := conn.QueryRow(ctx, `SELECT state_name, country_name FROM events WHERE source_id = $1`, sourceID).Scan(&l.state, &l.country); err != nil {
		t.Fatalf("labels for %s: %v", sourceID, err)
	}
	return l
}

func deref(s *string) string {
	if s == nil {
		return "<null>"
	}
	return *s
}

// TestBoundaryLoaderEndToEnd: load, skip, reload on an override change, and a
// crash before commit — the whole loader against real PostGIS.
func TestBoundaryLoaderEndToEnd(t *testing.T) {
	ctx := context.Background()
	conn := advConn(t, ctx)
	bndCleanup(t, ctx, conn)

	// What was there before: a 000012-style simplified outline for XB, and an
	// ADM1 row from an older source outside the new box, under an old name.
	if _, err := conn.Exec(ctx, `
		INSERT INTO admin_boundaries (country_code, country_name, adm_level, adm_name, geom) VALUES
		('XB', 'Land XB', 0, 'Land XB', ST_Multi(ST_MakeEnvelope(49.5, -30.5, 51.5, -28.5, 4326))),
		('XB', 'Old XB', 1, 'Old State', ST_Multi(ST_MakeEnvelope(55, -30, 56, -29, 4326)))`); err != nil {
		t.Fatalf("seed old boundaries: %v", err)
	}
	for _, ev := range []struct {
		id       string
		lon, lat float64
	}{
		{"BND_ALPHA", 50.25, -29.75}, {"BND_BETA", 50.75, -29.75}, {"BND_GAMMA", 50.1, -29.25},
		{"BND_OLD", 55.5, -29.5}, {"BND_SEA", 51.05, -29.05},
	} {
		advUpsertPoint(t, ctx, ev.id, "boundary loader fixture", ev.lon, ev.lat)
	}
	if got := bndEventLabels(t, ctx, conn, "BND_OLD"); deref(got.country) != "Old XB" {
		t.Fatalf("precondition: BND_OLD named %s, want Old XB", deref(got.country))
	}

	member := bndMember(t)
	srv := newBndServer(t, member)
	store := bndRepo(t)

	// ── First load ──
	m1 := bndManifest(t, member, nil)
	res, err := bndLoader(t, m1, store, srv).RunOnce(ctx, noRenew)
	if err != nil || len(res.Loaded) != 1 {
		t.Fatalf("first load: res=%+v err=%v", res, err)
	}
	if src := mustSource(t, ctx, store, "XB"); deref(src.License) != "cc-by-igo" || deref(src.Attribution) == "" ||
		deref(src.Vintage) != "2025-10-30" {
		t.Errorf("provenance license=%q attribution=%q vintage=%q; want the manifest's", deref(src.License), deref(src.Attribution), deref(src.Vintage))
	}
	// Migration 000021: the resource the link was resolved to, and the link.
	if src := mustSource(t, ctx, store, "XB"); deref(src.HDXResourceID) != "res-xbx" || src.HDXResourceLastModified == nil ||
		!src.HDXResourceLastModified.Equal(time.Date(2026, 12, 8, 2, 6, 6, 979271000, time.UTC)) ||
		deref(src.ArchiveURL) != srv.URL+"/dataset/xbx/resource/res-xbx/download/xbx_admin_boundaries.geojson.zip" {
		t.Errorf("HDX provenance resource=%q last_modified=%v link=%q; want res-xbx, 2026-12-08T02:06:06.979271Z and the resolved link",
			deref(src.HDXResourceID), src.HDXResourceLastModified, deref(src.ArchiveURL))
	}

	var adm1, adm0, multis, invalid, pcodes int
	if err := conn.QueryRow(ctx, `
		SELECT count(*) FILTER (WHERE adm_level = 1),
		       count(*) FILTER (WHERE adm_level = 0),
		       count(*) FILTER (WHERE GeometryType(geom) = 'MULTIPOLYGON'),
		       count(*) FILTER (WHERE NOT ST_IsValid(geom)),
		       count(*) FILTER (WHERE adm_level = 1 AND adm_pcode LIKE 'XB0_')
		FROM admin_boundaries WHERE country_code = 'XB'`).Scan(&adm1, &adm0, &multis, &invalid, &pcodes); err != nil {
		t.Fatal(err)
	}
	if adm1 != 3 || adm0 != 1 || multis != 4 || invalid != 0 || pcodes != 3 {
		t.Errorf("XB rows: adm1=%d adm0=%d multipolygons=%d invalid=%d pcodes=%d; want 3, 1 (old outline replaced), 4, 0, 3",
			adm1, adm0, multis, invalid, pcodes)
	}
	for id, want := range map[string]string{"BND_ALPHA": "Alpha", "BND_BETA": "Beta", "BND_GAMMA": "Gamma"} {
		if got := bndEventLabels(t, ctx, conn, id); deref(got.state) != want || deref(got.country) != "Land XB" {
			t.Errorf("%s: state=%s country=%s; want %s, Land XB", id, deref(got.state), deref(got.country), want)
		}
	}
	if got := bndEventLabels(t, ctx, conn, "BND_OLD"); got.country != nil {
		t.Errorf("BND_OLD kept the name of a deleted boundary: %s", deref(got.country))
	}

	sources, err := store.ListBoundarySources(ctx)
	if err != nil {
		t.Fatal(err)
	}
	src := sources["XB"]
	if src.EntrySHA256 == nil || *src.EntrySHA256 != m1.Entries[0].Hash() || src.ReenrichedAt == nil ||
		src.UnitCount == nil || *src.UnitCount != 3 || src.FailedEntrySHA256 != nil {
		t.Errorf("boundary_sources after load = %+v", src)
	}

	// ── Second run, unchanged entry: nothing downloaded ──
	res, err = bndLoader(t, m1, store, srv).RunOnce(ctx, noRenew)
	if err != nil || len(res.Skipped) != 1 || srv.hitCount() != 1 {
		t.Errorf("second run: res=%+v err=%v downloads=%d; want skipped with one download in total", res, err, srv.hitCount())
	}

	// ── Changed override, same member: reloads ──
	m2 := bndManifest(t, member, map[string]string{"Beta": "Beta Fixed"})
	res, err = bndLoader(t, m2, store, srv).RunOnce(ctx, noRenew)
	if err != nil || len(res.Loaded) != 1 || srv.hitCount() != 2 {
		t.Fatalf("override reload: res=%+v err=%v downloads=%d", res, err, srv.hitCount())
	}
	if got := bndEventLabels(t, ctx, conn, "BND_BETA"); deref(got.state) != "Beta Fixed" {
		t.Errorf("after the override, BND_BETA state = %s, want Beta Fixed", deref(got.state))
	}

	// ── Crash between the boundary write and re-enrichment ──
	m3 := bndManifest(t, member, map[string]string{"Beta": "Beta Again"})
	res, err = bndLoader(t, m3, crashingStore{store}, srv).RunOnce(ctx, noRenew)
	if err != nil || len(res.Failed) != 1 {
		t.Fatalf("crash run: res=%+v err=%v; want XB failed", res, err)
	}
	var betaRows int
	if err := conn.QueryRow(ctx, `SELECT count(*) FROM admin_boundaries WHERE country_code = 'XB' AND adm_name = 'Beta Fixed'`).Scan(&betaRows); err != nil {
		t.Fatal(err)
	}
	if betaRows != 1 {
		t.Errorf("after the crash, %d 'Beta Fixed' rows; want the old boundaries (1) in place", betaRows)
	}
	if got := bndEventLabels(t, ctx, conn, "BND_BETA"); deref(got.state) != "Beta Fixed" {
		t.Errorf("after the crash, BND_BETA state = %s, want the old name", deref(got.state))
	}
	sources, err = store.ListBoundarySources(ctx)
	if err != nil {
		t.Fatal(err)
	}
	src = sources["XB"]
	if src.EntrySHA256 == nil || *src.EntrySHA256 != m2.Entries[0].Hash() {
		t.Errorf("after the crash, entry_sha256 moved off the last committed entry")
	}
	if src.FailedEntrySHA256 == nil || *src.FailedEntrySHA256 != m3.Entries[0].Hash() || src.LastError == nil {
		t.Errorf("crash not recorded as a failure of the new entry: %+v", src)
	}
	if st := m3.Status(sources); st.Loaded != 1 || len(st.Failed) != 1 || st.Failed[0] != "XB" {
		t.Errorf("status after the crash = %+v, want loaded 1 and failed [XB]", st)
	}

	// Inside the box but in no state, and named nothing: the count the loader logs.
	n, err := store.CountUnnamedEventsInBBox(ctx, m3.Entries[0].BBox())
	if err != nil || n != 1 {
		t.Errorf("unnamed events in the box = %d (err %v), want 1 (BND_SEA)", n, err)
	}
}

// crashingStore fails every load transaction at re-enrichment, after the
// boundary rows were already written inside it.
type crashingStore struct{ database.BoundaryRepository }

func (s crashingStore) BeginBoundaryLoad(ctx context.Context, d time.Duration) (database.BoundaryLoadTx, error) {
	tx, err := s.BoundaryRepository.BeginBoundaryLoad(ctx, d)
	if err != nil {
		return nil, err
	}
	return crashingTx{tx}, nil
}

type crashingTx struct{ database.BoundaryLoadTx }

func (crashingTx) ReenrichEvents(context.Context, [4]float64, []string) (int64, error) {
	return 0, errors.New("injected crash between the boundary write and re-enrichment")
}

func TestBoundaryFailureOnFreshDatabaseRecordsOnlyTheFailure(t *testing.T) {
	ctx := context.Background()
	conn := advConn(t, ctx)
	bndCleanup(t, ctx, conn)
	store := bndRepo(t)

	// A first-ever failure creates a row with only the failure columns (P7 on a fresh database).
	at := time.Date(2026, 11, 26, 9, 0, 0, 0, time.UTC)
	if err := store.RecordBoundaryFailure(ctx, "XB", "aaaa", "checksum mismatch", at, false); err != nil {
		t.Fatalf("record failure: %v", err)
	}
	src := mustSource(t, ctx, store, "XB")
	if src.EntrySHA256 != nil || src.FailedAt == nil || !src.FailedAt.Equal(at) || deref(src.LastError) != "checksum mismatch" ||
		src.FailedTransient {
		t.Errorf("failure-only row = %+v", src)
	}

	// Migration 000019: the failure's kind round-trips, and the next failure
	// overwrites it (a transient one after a deterministic one, and back).
	if err := store.RecordBoundaryFailure(ctx, "XB", "aaaa", "download boundary archive: HTTP 503", at, true); err != nil {
		t.Fatalf("record transient failure: %v", err)
	}
	if !mustSource(t, ctx, store, "XB").FailedTransient {
		t.Error("a transient failure was stored as deterministic")
	}
	if err := store.RecordBoundaryFailure(ctx, "XB", "aaaa", "checksum mismatch", at, false); err != nil {
		t.Fatal(err)
	}
	if mustSource(t, ctx, store, "XB").FailedTransient {
		t.Error("a deterministic failure after a transient one kept the transient flag")
	}
}

// TestMigration000019RoundTripAndReplay: failed_transient defaults to false,
// down drops it, and down and up each run twice (§11.4).
func TestMigration000019RoundTripAndReplay(t *testing.T) {
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, testDSN)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer conn.Close(ctx)
	read := func(path string) string {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	up, down := read(migration000019Up), read(migration000019Down)
	tx, err := conn.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	columnExists := func() bool {
		var ok bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM information_schema.columns WHERE table_name = 'boundary_sources' AND column_name = 'failed_transient')`).Scan(&ok); err != nil {
			t.Fatal(err)
		}
		return ok
	}
	if !columnExists() {
		t.Fatal("precondition: 000019 is applied")
	}
	if _, err := tx.Exec(ctx, `INSERT INTO boundary_sources (country_code, failed_entry_sha256, failed_at) VALUES ('XT', 'a', now())`); err != nil {
		t.Fatal(err)
	}
	var transient bool
	if err := tx.QueryRow(ctx, `SELECT failed_transient FROM boundary_sources WHERE country_code = 'XT'`).Scan(&transient); err != nil {
		t.Fatal(err)
	}
	if transient {
		t.Error("failed_transient defaults to true; an old failure must keep the long window")
	}
	for i := 0; i < 2; i++ {
		if _, err := tx.Exec(ctx, down); err != nil {
			t.Fatalf("down (pass %d): %v", i+1, err)
		}
	}
	if columnExists() {
		t.Error("down left failed_transient behind")
	}
	for i := 0; i < 2; i++ {
		if _, err := tx.Exec(ctx, up); err != nil {
			t.Fatalf("up (pass %d): %v", i+1, err)
		}
	}
	if !columnExists() {
		t.Error("up did not restore failed_transient")
	}
}

// TestMigration000021RoundTripAndReplay: down drops the HDX provenance
// columns, up restores them, each run twice (§11.4), inside a rolled-back
// transaction. A row written before 000021 reads NULL in both.
func TestMigration000021RoundTripAndReplay(t *testing.T) {
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, testDSN)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer conn.Close(ctx)
	read := func(path string) string {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	up, down := read(migration000021Up), read(migration000021Down)
	tx, err := conn.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	columns := func() int {
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM information_schema.columns
			WHERE table_name = 'boundary_sources' AND column_name IN ('hdx_resource_id', 'hdx_resource_last_modified')`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if columns() != 2 {
		t.Fatal("precondition: 000021 is applied")
	}
	for i := 0; i < 2; i++ {
		if _, err := tx.Exec(ctx, down); err != nil {
			t.Fatalf("down (pass %d): %v", i+1, err)
		}
	}
	if n := columns(); n != 0 {
		t.Errorf("down left %d HDX provenance column(s)", n)
	}
	// A failure-only row, as a database before 000021 holds.
	if _, err := tx.Exec(ctx, `INSERT INTO boundary_sources (country_code, failed_entry_sha256, failed_at) VALUES ('XT', 'a', now())`); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if _, err := tx.Exec(ctx, up); err != nil {
			t.Fatalf("up (pass %d): %v", i+1, err)
		}
	}
	if n := columns(); n != 2 {
		t.Errorf("up restored %d of 2 columns", n)
	}
	var id *string
	var lm *time.Time
	if err := tx.QueryRow(ctx, `SELECT hdx_resource_id, hdx_resource_last_modified FROM boundary_sources WHERE country_code = 'XT'`).Scan(&id, &lm); err != nil {
		t.Fatal(err)
	}
	if id != nil || lm != nil {
		t.Errorf("an existing row got resource %v, last_modified %v; want NULL until its next load", id, lm)
	}
}

// TestMigration000022RoundTripAndReplay: down and up each apply twice, down
// brings back 000013's tie-break (the row with the lowest id, so the answer
// depends on which country loaded first) and up the stable one (the lowest
// country code). One area in two countries' files, as Abyei is in Sudan's and
// South Sudan's: ZY is inserted first but given the higher id, as a reload of
// ZY would.
func TestMigration000022RoundTripAndReplay(t *testing.T) {
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, testDSN)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer conn.Close(ctx)
	read := func(path string) string {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	up, down := read(migration000022Up), read(migration000022Down)
	tx, err := conn.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }() // nothing here is kept

	for _, r := range []struct {
		id            int
		code, country string
	}{{2000000102, "ZY", "Ytestland"}, {2000000101, "ZZ", "Testland"}} {
		if _, err := tx.Exec(ctx, `
			INSERT INTO admin_boundaries (id, country_code, country_name, adm_level, adm_name, geom)
			VALUES ($1, $2, $3, 1, 'Abyei Area', ST_Multi(ST_SetSRID(ST_MakeEnvelope(-31, -31, -30, -30), 4326)))`,
			r.id, r.code, r.country); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO events (source_id, source, title, category, status, geom, geom_type, latitude, longitude)
		VALUES ('MIG22_TIE', 'eonet', 'tie probe', 'floods', 'open',
		        ST_SetSRID(ST_MakePoint(-30.5, -30.5), 4326), 'Point', -30.5, -30.5)`); err != nil {
		t.Fatal(err)
	}
	country := func() string {
		var c *string
		if _, err := tx.Exec(ctx, `UPDATE events SET geom = geom WHERE source_id = 'MIG22_TIE'`); err != nil {
			t.Fatal(err)
		}
		if err := tx.QueryRow(ctx, `SELECT country_name FROM events WHERE source_id = 'MIG22_TIE'`).Scan(&c); err != nil {
			t.Fatal(err)
		}
		if c == nil {
			return "<NULL>"
		}
		return *c
	}
	if got := country(); got != "Ytestland" {
		t.Fatalf("precondition: 000022 applied, the tie should go to ZY; got %q", got)
	}
	for i := 0; i < 2; i++ {
		if _, err := tx.Exec(ctx, down); err != nil {
			t.Fatalf("down (pass %d): %v", i+1, err)
		}
	}
	if got := country(); got != "Testland" {
		t.Errorf("after down the tie went to %q; want Testland (000013: lowest id)", got)
	}
	for i := 0; i < 2; i++ {
		if _, err := tx.Exec(ctx, up); err != nil {
			t.Fatalf("up (pass %d): %v", i+1, err)
		}
	}
	if got := country(); got != "Ytestland" {
		t.Errorf("after up the tie went to %q; want Ytestland (lowest country code)", got)
	}
}

// TestListADM1CountryCodes: the countries with ADM1 rows, the half of the
// ingestion rule that comes from the database (spec §3). An ADM0-only country
// is not listed.
func TestListADM1CountryCodes(t *testing.T) {
	ctx := context.Background()
	conn := advConn(t, ctx)
	bndCleanup(t, ctx, conn)
	lister, ok := testRepo.(interface {
		ListADM1CountryCodes(context.Context) ([]string, error)
	})
	if !ok {
		t.Fatal("the repository does not list ADM1 countries")
	}
	has := func(code string) bool {
		codes, err := lister.ListADM1CountryCodes(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range codes {
			if c == code {
				return true
			}
		}
		return false
	}
	if has("XB") {
		t.Fatal("precondition: XB has no rows")
	}
	if _, err := conn.Exec(ctx, `INSERT INTO admin_boundaries (country_code, country_name, adm_level, adm_name, geom)
		VALUES ('XB', 'Land XB', 0, 'Land XB', ST_Multi(ST_MakeEnvelope(50, -30, 51, -29, 4326)))`); err != nil {
		t.Fatal(err)
	}
	if has("XB") {
		t.Error("a country with only an ADM0 outline was listed as having named states")
	}
	if _, err := conn.Exec(ctx, `INSERT INTO admin_boundaries (country_code, country_name, adm_level, adm_name, geom)
		VALUES ('XB', 'Land XB', 1, 'Alpha', ST_Multi(ST_MakeEnvelope(50, -30, 50.5, -29.5, 4326)))`); err != nil {
		t.Fatal(err)
	}
	if !has("XB") {
		t.Error("a country with ADM1 rows was not listed")
	}
}

// TestBoundaryAttemptMarker: the crash-loop guard's marker round trip. A
// marker alone makes a row; clearing it with another entry's hash keeps it;
// clearing it with its own hash removes a row that held nothing else; a
// recorded failure clears the marker of a row that has other columns.
func TestBoundaryAttemptMarker(t *testing.T) {
	ctx := context.Background()
	conn := advConn(t, ctx)
	bndCleanup(t, ctx, conn)
	store := bndRepo(t)

	at := time.Date(2026, 11, 29, 9, 0, 0, 0, time.UTC)
	if err := store.RecordBoundaryAttempt(ctx, "XB", "aaaa", at); err != nil {
		t.Fatalf("record attempt: %v", err)
	}
	src := mustSource(t, ctx, store, "XB")
	if deref(src.AttemptEntrySHA256) != "aaaa" || src.AttemptStartedAt == nil || !src.AttemptStartedAt.Equal(at) ||
		src.EntrySHA256 != nil || src.FailedEntrySHA256 != nil {
		t.Errorf("marker-only row = %+v", src)
	}
	if err := store.ClearBoundaryAttempt(ctx, "XB", "bbbb"); err != nil {
		t.Fatalf("clear with another hash: %v", err)
	}
	if deref(mustSource(t, ctx, store, "XB").AttemptEntrySHA256) != "aaaa" {
		t.Error("clearing with another entry's hash removed the marker")
	}
	if err := store.ClearBoundaryAttempt(ctx, "XB", "aaaa"); err != nil {
		t.Fatalf("clear: %v", err)
	}
	all, err := store.ListBoundarySources(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := all["XB"]; ok {
		t.Error("a row that held only the marker survived clearing it")
	}

	// A failure recorded over a marker clears the marker and keeps the failure.
	if err := store.RecordBoundaryAttempt(ctx, "XB", "cccc", at); err != nil {
		t.Fatal(err)
	}
	if err := store.RecordBoundaryFailure(ctx, "XB", "cccc", "previous attempt did not finish", at, false); err != nil {
		t.Fatal(err)
	}
	src = mustSource(t, ctx, store, "XB")
	if src.AttemptEntrySHA256 != nil || src.AttemptStartedAt != nil || deref(src.FailedEntrySHA256) != "cccc" {
		t.Errorf("after a failure the row = %+v; want the failure and no marker", src)
	}
	// A marker on a row with a failure is cleared without deleting the row.
	if err := store.RecordBoundaryAttempt(ctx, "XB", "dddd", at); err != nil {
		t.Fatal(err)
	}
	if err := store.ClearBoundaryAttempt(ctx, "XB", "dddd"); err != nil {
		t.Fatal(err)
	}
	src = mustSource(t, ctx, store, "XB")
	if src.AttemptEntrySHA256 != nil || deref(src.FailedEntrySHA256) != "cccc" {
		t.Errorf("after clearing the row = %+v; want the failure kept", src)
	}
}

func mustSource(t *testing.T, ctx context.Context, store database.BoundaryRepository, code string) models.BoundarySource {
	t.Helper()
	all, err := store.ListBoundarySources(ctx)
	if err != nil {
		t.Fatal(err)
	}
	got, ok := all[code]
	if !ok {
		t.Fatalf("no boundary_sources row for %s", code)
	}
	return got
}

// TestMigration000017RoundTripAndReplay: down then up (twice, §11.4) inside a
// rolled-back transaction, so the shared database is untouched.
func TestMigration000017RoundTripAndReplay(t *testing.T) {
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, testDSN)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer conn.Close(ctx)
	down, err := os.ReadFile(migration000017Down)
	if err != nil {
		t.Fatal(err)
	}
	up, err := os.ReadFile(migration000017Up)
	if err != nil {
		t.Fatal(err)
	}
	tx, err := conn.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	exists := func(q string) bool {
		var ok bool
		if err := tx.QueryRow(ctx, q).Scan(&ok); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
		return ok
	}
	const tableQ = `SELECT to_regclass('public.boundary_sources') IS NOT NULL`
	const columnQ = `SELECT EXISTS (SELECT 1 FROM information_schema.columns WHERE table_name = 'admin_boundaries' AND column_name = 'adm_pcode')`

	if !exists(tableQ) || !exists(columnQ) {
		t.Fatal("precondition: 000017 is applied")
	}
	if _, err := tx.Exec(ctx, string(down)); err != nil {
		t.Fatalf("down: %v", err)
	}
	if exists(tableQ) || exists(columnQ) {
		t.Error("down left boundary_sources or adm_pcode behind")
	}
	for i := 0; i < 2; i++ {
		if _, err := tx.Exec(ctx, string(up)); err != nil {
			t.Fatalf("up (pass %d): %v", i+1, err)
		}
	}
	if !exists(tableQ) || !exists(columnQ) {
		t.Error("up did not restore boundary_sources and adm_pcode")
	}
	// The constraints hold: a row with neither a load nor a failure is refused.
	if _, err := tx.Exec(ctx, `SAVEPOINT probe`); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO boundary_sources (country_code) VALUES ('XQ')`); err == nil {
		t.Error("an empty boundary_sources row was accepted")
	}
	if _, err := tx.Exec(ctx, `ROLLBACK TO SAVEPOINT probe`); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO boundary_sources (country_code, failed_entry_sha256, failed_at) VALUES ('nga', 'x', now())`); err == nil {
		t.Error("a non-alpha-2 country code was accepted")
	}
}

// TestMigration000018RoundTripAndReplay: vintage holds YYYY-MM-DD or YYYY;
// down clears the year-only load records (no day is invented) and keeps the
// others as dates; down and up are each replayable (each runs twice, §11.4).
func TestMigration000018RoundTripAndReplay(t *testing.T) {
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, testDSN)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer conn.Close(ctx)
	read := func(path string) string {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	up, down := read(migration000018Up), read(migration000018Down)
	tx, err := conn.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	insert := func(code, vintage string) error {
		_, err := tx.Exec(ctx, `
			INSERT INTO boundary_sources (country_code, country_name, levels, source, archive_url, member_sha256,
			                              entry_sha256, vintage, unit_count, loaded_at, reenriched_at)
			VALUES ($1, 'Land', 'adm0', 'geoboundaries', 'https://example.org/x', 'm', 'e', $2, 1, now(), now())`, code, vintage)
		return err
	}
	if err := insert("XD", "2025-10-30"); err != nil {
		t.Fatalf("full date refused: %v", err)
	}
	if err := insert("XY", "2015"); err != nil {
		t.Fatalf("year refused: %v", err)
	}
	if _, err := tx.Exec(ctx, `SAVEPOINT probe`); err != nil {
		t.Fatal(err)
	}
	if err := insert("XB", "2015-12"); err == nil {
		t.Error("a malformed vintage was accepted")
	}
	if _, err := tx.Exec(ctx, `ROLLBACK TO SAVEPOINT probe`); err != nil {
		t.Fatal(err)
	}

	// The attempt marker: a marker-only row is accepted, half a marker is not.
	if _, err := tx.Exec(ctx, `INSERT INTO boundary_sources (country_code, attempt_entry_sha256, attempt_started_at) VALUES ('XM', 'a', now())`); err != nil {
		t.Fatalf("marker-only row refused: %v", err)
	}
	if _, err := tx.Exec(ctx, `SAVEPOINT probe`); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO boundary_sources (country_code, attempt_entry_sha256) VALUES ('XH', 'a')`); err == nil {
		t.Error("a marker without its start time was accepted")
	}
	if _, err := tx.Exec(ctx, `ROLLBACK TO SAVEPOINT probe`); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO boundary_sources (country_code) VALUES ('XE')`); err == nil {
		t.Error("an empty boundary_sources row was accepted")
	}
	if _, err := tx.Exec(ctx, `ROLLBACK TO SAVEPOINT probe`); err != nil {
		t.Fatal(err)
	}

	for i := 0; i < 2; i++ {
		if _, err := tx.Exec(ctx, down); err != nil {
			t.Fatalf("down (pass %d): %v", i+1, err)
		}
	}
	columnExists := func(col string) bool {
		var ok bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM information_schema.columns WHERE table_name = 'boundary_sources' AND column_name = $1)`, col).Scan(&ok); err != nil {
			t.Fatal(err)
		}
		return ok
	}
	for _, col := range []string{"license", "attribution", "attempt_entry_sha256", "attempt_started_at"} {
		if columnExists(col) {
			t.Errorf("down left column %s behind", col)
		}
	}
	var marker int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM boundary_sources WHERE country_code = 'XM'`).Scan(&marker); err != nil {
		t.Fatal(err)
	}
	if marker != 0 {
		t.Error("down kept a marker-only row, which 000017's check refuses")
	}
	var typ string
	if err := tx.QueryRow(ctx, `SELECT data_type FROM information_schema.columns WHERE table_name = 'boundary_sources' AND column_name = 'vintage'`).Scan(&typ); err != nil {
		t.Fatal(err)
	}
	if typ != "date" {
		t.Errorf("after down vintage is %s, want date", typ)
	}
	var n int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM boundary_sources WHERE country_code = 'XY'`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Error("down kept a year-only load record, which a DATE cannot hold without inventing a day")
	}

	for i := 0; i < 2; i++ {
		if _, err := tx.Exec(ctx, up); err != nil {
			t.Fatalf("up (pass %d): %v", i+1, err)
		}
	}
	var v string
	if err := tx.QueryRow(ctx, `SELECT vintage FROM boundary_sources WHERE country_code = 'XD'`).Scan(&v); err != nil {
		t.Fatal(err)
	}
	if v != "2025-10-30" {
		t.Errorf("vintage after down and up = %q, want 2025-10-30", v)
	}
	for _, col := range []string{"license", "attribution", "attempt_entry_sha256", "attempt_started_at"} {
		if !columnExists(col) {
			t.Errorf("up did not restore column %s", col)
		}
	}
}
