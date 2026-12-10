package boundaries

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"hash/crc32"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// Task 4.6: the archive is streamed to a temporary file, and the file is
// removed on every way out of download. Each test points TempDir at its own
// directory, checks through the spooled seam that the archive really was on
// disk (so an empty directory afterwards is not empty because nothing was
// ever written), and checks the directory is empty at the end.

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// spoolFixture is one XA entry served by srv, with the loader's temp files in
// dir.
type spoolFixture struct {
	srv     *archiveServer
	l       *Loader
	e       Entry
	dir     string
	archive []byte

	mu   sync.Mutex
	seen []spoolSighting
}

// spoolSighting is what the spooled seam saw: the file's path, whether it
// existed and its size on disk at that moment.
type spoolSighting struct {
	path   string
	exists bool
	size   int64
}

func newSpoolFixture(t *testing.T, servedMember, manifestMember []byte) *spoolFixture {
	t.Helper()
	fx := &spoolFixture{srv: newArchiveServer(t), dir: t.TempDir()}
	fx.archive = zipOf(t, map[string][]byte{"xa_admin1.geojson": servedMember, "xa_admin2.geojson": servedMember})
	url := fx.srv.serve("/xa.zip", fx.archive)
	fx.l = newTestLoader(parseManifest(t, fx.srv.entry("XA", url, manifestMember)), newFakeStore(), fx.srv)
	fx.l.cfg.TempDir = fx.dir
	fx.l.spooled = func(path string, _ int64) {
		s := spoolSighting{path: path}
		if info, err := os.Stat(path); err == nil {
			s.exists, s.size = true, info.Size()
		}
		fx.mu.Lock()
		fx.seen = append(fx.seen, s)
		fx.mu.Unlock()
	}
	fx.e, _ = fx.l.manifest.Entry("XA")
	return fx
}

// wrapDownload lets a test change the archive's response.
func (fx *spoolFixture) wrapDownload(change func(*http.Request, *http.Response)) {
	base := fx.srv.Client().Transport
	fx.l.client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		resp, err := base.RoundTrip(r)
		if err == nil && r.URL.Path == "/xa.zip" {
			change(r, resp)
		}
		return resp, err
	})
}

// assertSpooledThenRemoved: the archive was on disk (at least minBytes of
// it) while download ran, and nothing is left in the directory now.
func (fx *spoolFixture) assertSpooledThenRemoved(t *testing.T, minBytes int64) {
	t.Helper()
	fx.mu.Lock()
	seen := append([]spoolSighting(nil), fx.seen...)
	fx.mu.Unlock()
	if len(seen) != 1 {
		t.Fatalf("spooled seam called %d times, want 1", len(seen))
	}
	s := seen[0]
	if !s.exists || s.size < minBytes {
		t.Fatalf("archive not on disk during the download: %+v, want at least %d bytes", s, minBytes)
	}
	if filepath.Dir(s.path) != fx.dir || !strings.HasPrefix(filepath.Base(s.path), spoolPrefix) {
		t.Errorf("temp file %s is not in TempDir %s with prefix %s", s.path, fx.dir, spoolPrefix)
	}
	left, err := os.ReadDir(fx.dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(left) != 0 {
		t.Errorf("temp files left behind: %v", left)
	}
}

func TestDownloadRemovesTempFileOnSuccess(t *testing.T) {
	member := twoStates(t)
	fx := newSpoolFixture(t, member, member)
	f, err := fx.l.fetchMember(context.Background(), fx.e)
	if err != nil {
		t.Fatal(err)
	}
	if string(f.member) != string(member) || f.archiveBytes != int64(len(fx.archive)) {
		t.Errorf("member %d bytes, archive %d bytes; want %d and %d", len(f.member), f.archiveBytes, len(member), len(fx.archive))
	}
	fx.assertSpooledThenRemoved(t, int64(len(fx.archive)))
}

func TestDownloadRemovesTempFileOnFailure(t *testing.T) {
	t.Run("checksum", func(t *testing.T) {
		fx := newSpoolFixture(t, twoStates(t), []byte("not the served member"))
		if _, err := fx.l.fetchMember(context.Background(), fx.e); !errors.Is(err, ErrChecksumMismatch) {
			t.Fatalf("err = %v, want ErrChecksumMismatch", err)
		}
		fx.assertSpooledThenRemoved(t, int64(len(fx.archive)))
	})
	t.Run("over the disk cap without a Content-Length", func(t *testing.T) {
		member := twoStates(t)
		fx := newSpoolFixture(t, member, member)
		fx.l.cfg.MaxArchiveBytes = 100
		fx.wrapDownload(func(_ *http.Request, resp *http.Response) { resp.ContentLength = -1 })
		_, err := fx.l.fetchMember(context.Background(), fx.e)
		if !errors.Is(err, ErrArchiveTooLarge) || IsTransient(err) {
			t.Fatalf("err = %v (transient %v), want a deterministic ErrArchiveTooLarge", err, IsTransient(err))
		}
		fx.assertSpooledThenRemoved(t, 101) // the cap plus the one byte that proves it is over
	})
	t.Run("member over the memory cap", func(t *testing.T) {
		member := twoStates(t)
		fx := newSpoolFixture(t, member, member)
		fx.l.cfg.MaxMemberBytes = int64(len(member) - 1)
		_, err := fx.l.fetchMember(context.Background(), fx.e)
		if !errors.Is(err, ErrArchiveTooLarge) || IsTransient(err) {
			t.Fatalf("err = %v, want a deterministic ErrArchiveTooLarge", err)
		}
		fx.assertSpooledThenRemoved(t, int64(len(fx.archive)))
	})
	t.Run("body cut off", func(t *testing.T) {
		member := twoStates(t)
		fx := newSpoolFixture(t, member, member)
		fx.wrapDownload(func(_ *http.Request, resp *http.Response) {
			resp.Body = &brokenBody{r: io.LimitReader(resp.Body, 64), err: io.ErrUnexpectedEOF}
		})
		_, err := fx.l.fetchMember(context.Background(), fx.e)
		if err == nil || !IsTransient(err) {
			t.Fatalf("err = %v, want a transient read error", err)
		}
		fx.assertSpooledThenRemoved(t, 64)
	})
}

// brokenBody reads r, then fails with err (or panics, or waits for a
// cancellation, when those are set).
type brokenBody struct {
	r      io.Reader
	err    error
	panics bool
	wait   func() error
}

func (b *brokenBody) Read(p []byte) (int, error) {
	n, err := b.r.Read(p)
	if n > 0 {
		return n, nil
	}
	if err != io.EOF {
		return 0, err
	}
	switch {
	case b.panics:
		panic("boundary body reader exploded")
	case b.wait != nil:
		return 0, b.wait()
	}
	return 0, b.err
}

func (b *brokenBody) Close() error { return nil }

func TestDownloadRemovesTempFileOnPanic(t *testing.T) {
	member := twoStates(t)
	fx := newSpoolFixture(t, member, member)
	fx.wrapDownload(func(_ *http.Request, resp *http.Response) {
		resp.Body = &brokenBody{r: io.LimitReader(resp.Body, 64), panics: true}
	})
	func() {
		defer func() {
			if r := recover(); r == nil {
				t.Fatal("the body's panic did not reach the caller")
			}
		}()
		_, _ = fx.l.fetchMember(context.Background(), fx.e)
	}()
	fx.assertSpooledThenRemoved(t, 64)
}

func TestDownloadRemovesTempFileWhenCancelled(t *testing.T) {
	member := twoStates(t)
	fx := newSpoolFixture(t, member, member)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	fx.wrapDownload(func(r *http.Request, resp *http.Response) {
		resp.Body = &brokenBody{r: io.LimitReader(resp.Body, 64), wait: func() error {
			cancel() // the run is shut down mid-download
			<-r.Context().Done()
			return r.Context().Err()
		}}
	})
	_, err := fx.l.fetchMember(ctx, fx.e)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	fx.assertSpooledThenRemoved(t, 64)
}

// TestRunStartSweepsLeftoverTempFilesOfAnyAge: a process killed mid-download
// (an OOM kill) cannot run its deferred removal, so the next loader run, which
// holds the lease, removes every spool file at its start, however recent. Only
// files of the exact spool shape go. Fail-proof: without the sweep in
// prepareTempDir the leftovers stay.
func TestRunStartSweepsLeftoverTempFilesOfAnyAge(t *testing.T) {
	member := twoStates(t)
	fx := newSpoolFixture(t, member, member)
	write := func(name string, age time.Duration) string {
		p := filepath.Join(fx.dir, name)
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		when := time.Now().Add(-age)
		if err := os.Chtimes(p, when, when); err != nil {
			t.Fatal(err)
		}
		return p
	}
	fresh := write(spoolPrefix+"1234567"+spoolSuffix, 5*time.Second) // OOM-killed a moment ago
	old := write(spoolPrefix+"89"+spoolSuffix, time.Hour)
	keep := []string{
		write(spoolPrefix+"killed"+spoolSuffix, time.Hour),         // not the CreateTemp shape
		write("not-ours.download", time.Hour),                      // another prefix
		write(spoolPrefix+"1234567"+spoolSuffix+".bak", time.Hour), // another suffix
	}
	if res, err := fx.l.RunOnce(context.Background(), alwaysRenew); err != nil || len(res.Loaded) != 1 {
		t.Fatalf("loaded %v failed %v err %v", res.Loaded, res.Failed, err)
	}
	for _, p := range []string{fresh, old} {
		if _, err := os.Stat(p); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("leftover %s not swept: %v", filepath.Base(p), err)
		}
	}
	for _, p := range keep {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("%s removed by the sweep: %v", filepath.Base(p), err)
		}
	}
}

// TestRunStopsOnAnUnusableTempDir: a missing BOUNDARY_TMP_DIR (or a volume
// the API's user cannot write) stops the run before any download, records no
// failure (it is not the countries' fault, and a recorded failure would hold
// them back after the fix), and /health names the directory and the fix.
// Fixing it clears the problem on the next run. Fail-proof: without the check
// in prepareTempDir the run downloads, records a transient failure and /health
// says nothing.
func TestRunStopsOnAnUnusableTempDir(t *testing.T) {
	member := twoStates(t)
	fx := newSpoolFixture(t, member, member)
	missing := filepath.Join(fx.dir, "missing")
	asFile := filepath.Join(fx.dir, "a-file")
	if err := os.WriteFile(asFile, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	store := fx.l.store.(*fakeStore)
	status := NewStatusReporter(fx.l.manifest, fakeStatusStore{store, fakeADM1{}}).WithTempDirCheck(fx.l.TempDirProblem)
	for _, dir := range []string{missing, asFile} {
		fx.l.cfg.TempDir = dir
		_, err := fx.l.RunOnce(context.Background(), alwaysRenew)
		if !errors.Is(err, ErrTempDirUnusable) {
			t.Fatalf("%s: err = %v, want ErrTempDirUnusable", dir, err)
		}
		if n := fx.srv.hitCount("/xa.zip"); n != 0 || len(store.failures) != 0 {
			t.Fatalf("%s: downloads %d, failures %v; want none", dir, n, store.failures)
		}
		st, err := status.BoundaryStatus(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{"BOUNDARY_TMP_DIR", dir, "chown"} {
			if !strings.Contains(st.TempDirError, want) {
				t.Errorf("%s: temp_dir_error %q lacks %q", dir, st.TempDirError, want)
			}
		}
	}
	if err := os.Mkdir(missing, 0o700); err != nil {
		t.Fatal(err)
	}
	fx.l.cfg.TempDir = missing
	if res, err := fx.l.RunOnce(context.Background(), alwaysRenew); err != nil || len(res.Loaded) != 1 {
		t.Fatalf("after the fix: loaded %v err %v", res.Loaded, err)
	}
	if st, _ := status.BoundaryStatus(context.Background()); st.TempDirError != "" {
		t.Errorf("temp_dir_error %q after the fix; want it cleared", st.TempDirError)
	}
}

// TestDownloadTempDirFailureIsTransient: a missing or unwritable temp
// directory is the host's fault, not the file's, so it is retried after
// TransientRetryAfter.
func TestDownloadTempDirFailureIsTransient(t *testing.T) {
	member := twoStates(t)
	fx := newSpoolFixture(t, member, member)
	fx.l.cfg.TempDir = filepath.Join(fx.dir, "missing")
	_, err := fx.l.fetchMember(context.Background(), fx.e)
	if err == nil || !IsTransient(err) {
		t.Fatalf("err = %v, want a transient temp-file error", err)
	}
	if strings.Contains(err.Error(), fx.srv.URL) {
		t.Errorf("error names the download URL: %v", err)
	}
}

// TestExtractMemberRefusesAnOverstatedDeclaredSize: a member whose header
// declares more than MaxMemberBytes is refused from the header, before any
// buffer is sized from it (spool.go, b.Grow). The archive's real content is
// small. Fail-proof: without the declared-size check the buffer is sized from
// the header and the read fails with "unexpected EOF", not ErrArchiveTooLarge.
func TestExtractMemberRefusesAnOverstatedDeclaredSize(t *testing.T) {
	content := []byte(`{"type":"FeatureCollection","features":[]}`)
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, err := zw.CreateRaw(&zip.FileHeader{
		Name:               "xa_admin1.geojson",
		Method:             zip.Store,
		CRC32:              crc32.ChecksumIEEE(content),
		CompressedSize64:   uint64(len(content)),
		UncompressedSize64: 1 << 20, // the header claims 1 MiB
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write(content); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	archive := buf.Bytes()
	_, err = extractMember(bytes.NewReader(archive), int64(len(archive)), "xa_admin1.geojson", 1024)
	if !errors.Is(err, ErrArchiveTooLarge) || IsTransient(err) {
		t.Fatalf("err = %v, want a deterministic ErrArchiveTooLarge from the declared size", err)
	}
	if !strings.Contains(err.Error(), "1048576 bytes uncompressed") {
		t.Errorf("err = %v, want it to name the declared size", err)
	}
}
