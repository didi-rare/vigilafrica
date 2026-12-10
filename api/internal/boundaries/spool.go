package boundaries

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

// Task 4.6: an archive is streamed to a temporary file instead of memory, so
// a 333 MB zip (DR Congo's, 2026-12-10) costs disk, not heap. Only the one
// member the entry names is read back into memory, under MaxMemberBytes. The
// temporary file is removed on every way out of download: success, an error,
// a panic and a cancelled context (all are deferred removals). A process
// killed outright (OOM, SIGKILL) cannot run them, so the next download sweeps
// leftovers first (sweepStaleSpools).

// spoolPattern names the temporary archive files; sweepStaleSpools removes
// only files of this shape.
const (
	spoolPrefix  = "vigil-boundary-"
	spoolSuffix  = ".download"
	spoolPattern = spoolPrefix + "*" + spoolSuffix
)

// localDiskError is a failure of the temporary file itself (the directory is
// missing or unwritable, the disk is full). It is the host's fault, not the
// file's, so it is transient: retried after TransientRetryAfter instead of
// held for a day.
func localDiskError(op string, err error) error {
	return &transientError{err: fmt.Errorf("boundary download temp file: %s: %w", op, err)}
}

// spoolWriter records a write error so download can tell the disk's failure
// from the connection's: io.Copy returns either.
type spoolWriter struct {
	f   *os.File
	err error
}

func (w *spoolWriter) Write(p []byte) (int, error) {
	n, err := w.f.Write(p)
	if err != nil {
		w.err = err
	}
	return n, err
}

// tempDir is where archives are spooled: BOUNDARY_TMP_DIR, else os.TempDir().
func (l *Loader) tempDir() string {
	if l.cfg.TempDir != "" {
		return l.cfg.TempDir
	}
	return os.TempDir()
}

// sweepStaleSpools removes spool files left by a process that was killed
// mid-download. The lease means only one loader downloads at a time; a file
// still being written has a fresh modification time, so only files older than
// olderThan are removed. Errors are ignored: a leftover costs disk, not
// correctness, and the next run tries again.
func sweepStaleSpools(dir string, olderThan time.Duration, now time.Time) int {
	matches, err := filepath.Glob(filepath.Join(dir, spoolPattern))
	if err != nil {
		return 0
	}
	removed := 0
	for _, p := range matches {
		info, err := os.Lstat(p)
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		if now.Sub(info.ModTime()) < olderThan {
			continue
		}
		if os.Remove(p) == nil {
			removed++
		}
	}
	return removed
}

// download fetches link through the https-only redirect policy into a
// temporary file capped at MaxArchiveBytes, then returns the member (read from
// the file under MaxMemberBytes and verified against member_sha256) and the
// archive's size.
func (l *Loader) download(dctx context.Context, e Entry, link string) (member []byte, archiveBytes int64, err error) {
	req, err := http.NewRequestWithContext(dctx, http.MethodGet, link, nil)
	if err != nil {
		return nil, 0, fmt.Errorf("build boundary download request: %w", redactErr(err))
	}
	req.Header.Set("User-Agent", userAgent)
	resp, err := l.client.Do(req)
	if err != nil {
		// *url.Error's text holds the URL of the hop that failed, which after
		// HDX's redirect is a signed storage URL.
		err = fmt.Errorf("download boundary archive: %w", redactErr(err))
		if transientNetworkError(err) {
			err = &transientError{err: err}
		}
		return nil, 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		err := fmt.Errorf("download boundary archive: HTTP %d", resp.StatusCode)
		if transientStatus(resp.StatusCode) {
			err = &transientError{err: err}
		}
		return nil, 0, err
	}
	maxBytes := l.cfg.MaxArchiveBytes
	if resp.ContentLength > maxBytes {
		return nil, 0, fmt.Errorf("%w: Content-Length %d > %d bytes", ErrArchiveTooLarge, resp.ContentLength, maxBytes)
	}

	dir := l.tempDir()
	if n := sweepStaleSpools(dir, l.cfg.DownloadTimeout, l.now()); n > 0 {
		l.log.Warn("removed boundary download temp files left by an earlier process", "count", n, "dir", dir)
	}
	f, err := os.CreateTemp(dir, spoolPattern)
	if err != nil {
		return nil, 0, localDiskError("create", err)
	}
	// Deferred in this order so the file is closed before it is removed
	// (Windows refuses to remove an open file). Both run on a panic too.
	defer func() {
		if rmErr := os.Remove(f.Name()); rmErr != nil && !errors.Is(rmErr, os.ErrNotExist) {
			l.log.Warn("could not remove boundary download temp file", "path", f.Name(), "err", rmErr)
		}
	}()
	defer f.Close()
	if l.spooled != nil {
		defer func() { l.spooled(f.Name(), archiveBytes) }()
	}

	w := &spoolWriter{f: f}
	n, err := io.Copy(w, io.LimitReader(resp.Body, maxBytes+1))
	archiveBytes = n
	if err != nil {
		if w.err != nil {
			return nil, n, localDiskError("write", w.err)
		}
		// A body cut off mid-download: the connection, not the file.
		err = fmt.Errorf("read boundary archive: %w", redactErr(err))
		if transientNetworkError(err) {
			err = &transientError{err: err}
		}
		return nil, n, err
	}
	if n > maxBytes {
		return nil, n, fmt.Errorf("%w: more than %d bytes", ErrArchiveTooLarge, maxBytes)
	}

	if e.Member != "" {
		member, err = extractMember(f, n, e.Member, l.cfg.MaxMemberBytes)
	} else {
		member, err = readWhole(f, n, l.cfg.MaxMemberBytes, redactURL(link))
	}
	if err != nil {
		return nil, n, err
	}
	sum := sha256.Sum256(member)
	if got := hex.EncodeToString(sum[:]); got != e.MemberSHA256 {
		return nil, n, fmt.Errorf("%w: %s: manifest %s, downloaded %s", ErrChecksumMismatch, memberLabel(e, link), e.MemberSHA256, got)
	}
	return member, n, nil
}

// readWhole reads a downloaded file that is itself the member (an entry with
// no member name), under maxBytes.
func readWhole(f *os.File, size, maxBytes int64, label string) ([]byte, error) {
	if size > maxBytes {
		return nil, fmt.Errorf("%w: member %s is %d bytes", ErrArchiveTooLarge, label, size)
	}
	data := make([]byte, size)
	if _, err := f.ReadAt(data, 0); err != nil && !errors.Is(err, io.EOF) {
		return nil, localDiskError("read", err)
	}
	return data, nil
}

// extractMember reads exactly one named member of the archive in r; nothing
// else in it is decompressed.
func extractMember(r io.ReaderAt, size int64, name string, maxBytes int64) ([]byte, error) {
	zr, err := zip.NewReader(r, size)
	if err != nil {
		return nil, fmt.Errorf("open boundary archive: %w", err)
	}
	for _, f := range zr.File {
		if f.Name != name {
			continue
		}
		if f.UncompressedSize64 > uint64(maxBytes) {
			return nil, fmt.Errorf("%w: member %s is %d bytes uncompressed", ErrArchiveTooLarge, name, f.UncompressedSize64)
		}
		rc, err := f.Open()
		if err != nil {
			return nil, fmt.Errorf("open boundary member %s: %w", name, err)
		}
		defer rc.Close()
		// The declared size is not trusted: the read is capped too.
		// Sized from the (capped) declared size so the buffer is not regrown
		// while a 100 MB member is read.
		var b bytes.Buffer
		b.Grow(int(f.UncompressedSize64) + bytes.MinRead)
		if _, err := b.ReadFrom(io.LimitReader(rc, maxBytes+1)); err != nil {
			return nil, fmt.Errorf("read boundary member %s: %w", name, err)
		}
		if int64(b.Len()) > maxBytes {
			return nil, fmt.Errorf("%w: member %s", ErrArchiveTooLarge, name)
		}
		return b.Bytes(), nil
	}
	return nil, fmt.Errorf("%w: %s", ErrMemberNotFound, name)
}
