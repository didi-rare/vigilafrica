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
	"log/slog"
	"net/http"
	"time"

	"vigilafrica/api/internal/database"
	"vigilafrica/api/internal/models"
)

// Sentinel errors a caller or test may branch on (§4.8).
var (
	// ErrLeaseRenewal: the scheduler lease could not be renewed (an error, or
	// another holder has it). The run stops; nothing more is written.
	ErrLeaseRenewal = errors.New("boundary loader: scheduler lease renewal failed")
	// ErrChecksumMismatch: the downloaded member is not the file the manifest
	// names (decision P7). Fixed by a reviewed manifest update.
	ErrChecksumMismatch = errors.New("boundary member checksum mismatch")
	// ErrArchiveTooLarge: the archive or member exceeds BOUNDARY_MAX_ARCHIVE_BYTES.
	ErrArchiveTooLarge = errors.New("boundary archive exceeds the size limit")
	// ErrMemberNotFound: the archive has no member with the manifest's name.
	ErrMemberNotFound = errors.New("boundary member not found in archive")
	// ErrNoFeatures: the member has no features.
	ErrNoFeatures = errors.New("boundary file has no features")
	// ErrFeatureWithoutName: an ADM1 feature has no value in name_field.
	ErrFeatureWithoutName = errors.New("boundary feature has no name")
	// ErrAttemptDidNotFinish: the previous attempt at this entry left its
	// attempt marker, so the process died mid-country (crash or OOM kill).
	ErrAttemptDidNotFinish = errors.New("previous attempt did not finish; possible crash or OOM kill")
	// ErrBadGeoJSON: the member is not a usable WGS84 polygon FeatureCollection.
	ErrBadGeoJSON = errors.New("boundary file is not a usable GeoJSON FeatureCollection")
	// ErrUnusedOverride: a name_overrides key names no feature of the
	// (checksum-pinned) member, so the manifest is wrong.
	ErrUnusedOverride = errors.New("name override matches no feature in the source")
)

const (
	userAgent = "VigilAfrica-boundary-loader/1.0"
	// maxLastErrorLen bounds boundary_sources.last_error.
	maxLastErrorLen = 2000
	// failureRecordTimeout bounds recording a failure after the run's context
	// has been cancelled.
	failureRecordTimeout = 10 * time.Second
	// maxRedirects caps redirect hops on a download (HDX answers with one, to
	// its storage).
	maxRedirects = 5
	// unnamedCountTimeout bounds the diagnostic count after a commit, so a
	// slow count cannot age the lease; a timeout there is logged, not a
	// failure.
	unnamedCountTimeout = 10 * time.Second
	// dbCallTimeout bounds each bookkeeping query outside the load
	// transaction: reading boundary_sources and writing the attempt marker.
	dbCallTimeout = 15 * time.Second
	// leaseRenewInterval: the loader renews the lease at least this often,
	// whether or not it attempts an entry, so a long stretch of skipped or
	// deferred entries cannot age it.
	leaseRenewInterval = time.Minute
)

// Every phase of a run that owns the scheduler lease is bounded below its
// 5-minute TTL and starts right after a renewal (review of the continental
// ingestion PR): reading boundary_sources and the attempt marker
// (dbCallTimeout), resolving an HDX link (HDXAPITimeout), the download
// (DownloadTimeout), parsing (ParseTimeout), the transaction (TxTimeout) and
// the post-commit count (unnamedCountTimeout). So a phase that hangs stops
// before the lease it renewed could lapse, and no second holder can take the
// lease while this one is still working.

// ErrInsecureRedirect: a download redirected to a non-https URL, or redirected
// more than maxRedirects times.
var ErrInsecureRedirect = errors.New("boundary download redirect refused")

// httpsOnlyRedirect keeps every hop of a download on https; the manifest's own
// URL is already https-only (validate).
func httpsOnlyRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= maxRedirects {
		return fmt.Errorf("%w: more than %d redirects", ErrInsecureRedirect, maxRedirects)
	}
	if req.URL.Scheme != "https" {
		// redactURL, not URL.Redacted(): Redacted keeps the query, which on a
		// signed storage URL is a credential.
		return fmt.Errorf("%w: to %s URL %s", ErrInsecureRedirect, req.URL.Scheme, redactURL(req.URL.String()))
	}
	return nil
}

// Loader loads the manifest's boundaries. It is safe to call Run repeatedly;
// it is not safe to call Run concurrently with itself (the scheduler lease is
// what serialises runs across processes, and the scheduler goroutine within one).
type Loader struct {
	manifest *Manifest
	store    database.BoundaryRepository
	client   *http.Client
	cfg      Config
	log      *slog.Logger

	// Seams for tests in this package; set by NewLoader. withTimeout is
	// context.WithTimeout (a fake clock's in the lease tests); parse is
	// parseUnits.
	now         func() time.Time
	sleep       func(context.Context, time.Duration) error
	withTimeout func(context.Context, time.Duration) (context.Context, context.CancelFunc)
	parse       func(context.Context, []byte, Entry, *slog.Logger) ([]models.BoundaryUnit, error)
}

// bound gives one phase its time limit.
func (l *Loader) bound(ctx context.Context, d time.Duration) (context.Context, context.CancelFunc) {
	return l.withTimeout(ctx, d)
}

// NewLoader builds a loader. client may be nil (a client with
// cfg.DownloadTimeout is made); its redirect policy is replaced by an
// https-only one. log may be nil (slog.Default()).
func NewLoader(m *Manifest, store database.BoundaryRepository, client *http.Client, cfg Config, log *slog.Logger) *Loader {
	if client == nil {
		client = &http.Client{Timeout: cfg.DownloadTimeout}
	}
	// A copy, so the caller's client is not modified; the redirect policy is
	// enforced whatever client is passed in.
	c := *client
	c.CheckRedirect = httpsOnlyRedirect
	client = &c
	if log == nil {
		log = slog.Default()
	}
	return &Loader{
		manifest: m,
		store:    store,
		client:   client,
		cfg:      cfg,
		log:      log,
		now:      time.Now,
		sleep:    sleepCtx,

		withTimeout: context.WithTimeout,
		parse:       parseUnits,
	}
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// RunResult summarises one run by country code.
type RunResult struct {
	Loaded   []string // loaded in this run
	Skipped  []string // entry unchanged since its last load
	Deferred []string // failed recently with this entry; retry window not over
	Failed   []string // attempted in this run and failed
	// NotReached: the run's budget (BOUNDARY_RUN_BUDGET) was spent before the
	// entry was started. Not recorded as a failure; the next run tries it.
	NotReached []string
}

// Run implements the scheduler's boundary step; see RunOnce.
func (l *Loader) Run(ctx context.Context, renewLease func(context.Context) error) error {
	_, err := l.RunOnce(ctx, renewLease)
	return err
}

// RunOnce visits every manifest entry in order (spec §2). One country's
// failure is recorded and logged and does not stop the others. The returned
// error is reserved for what stops the whole run: the context ending, the
// lease renewal failing (wraps ErrLeaseRenewal), or boundary_sources being
// unreadable.
func (l *Loader) RunOnce(ctx context.Context, renewLease func(context.Context) error) (RunResult, error) {
	var res RunResult
	start := l.now()
	l.log.Info("boundary load started", "countries", len(l.manifest.Entries), "manifest_sha256", l.manifest.Checksum())

	// lastRenewal: when the lease was last renewed. Renewing here too means
	// the run's first reads do not depend on how long ago the caller took it.
	var lastRenewal time.Time
	renew := func(ctx context.Context, when string) error {
		if err := renewLease(ctx); err != nil {
			return fmt.Errorf("%w: %s: %w", ErrLeaseRenewal, when, err)
		}
		lastRenewal = l.now()
		return nil
	}
	if err := renew(ctx, "at the start of the boundary load"); err != nil {
		return res, err
	}
	lctx, lcancel := l.bound(ctx, dbCallTimeout)
	sources, err := l.store.ListBoundarySources(lctx)
	lcancel()
	if err != nil {
		return res, fmt.Errorf("boundary loader: %w", err)
	}

	for i, e := range l.manifest.Entries {
		if err := ctx.Err(); err != nil {
			return res, err
		}
		// Skipped and deferred entries reach no renewal of their own, so the
		// lease is renewed on elapsed time whatever the entry turns out to be.
		if l.now().Sub(lastRenewal) >= leaseRenewInterval {
			if err := renew(ctx, "before "+e.Code); err != nil {
				return res, err
			}
		}
		elog := l.log.With("country", e.Code)
		src, known := sources[e.Code]

		if known && src.EntrySHA256 != nil && *src.EntrySHA256 == e.Hash() && src.ReenrichedAt != nil {
			res.Skipped = append(res.Skipped, e.Code)
			elog.Debug("boundary load skipped: entry unchanged")
			continue
		}
		// Crash-loop guard: an attempt marker for this same entry means the
		// previous attempt never finished, recorded neither a load nor a
		// failure: the process died mid-country (for example an OOM kill
		// under the container's memory limit). Retrying it first on every
		// restart would loop with ingestion blocked behind it, so it becomes a
		// failure dated from the attempt and waits out the retry window. A
		// changed entry has a new hash and is tried at once.
		if known && src.AttemptEntrySHA256 != nil && *src.AttemptEntrySHA256 == e.Hash() {
			started := l.now()
			if src.AttemptStartedAt != nil {
				started = *src.AttemptStartedAt
			}
			msg := fmt.Sprintf("%v: started %s", ErrAttemptDidNotFinish, started.UTC().Format(time.RFC3339))
			elog.Error("boundary load: the previous attempt did not finish; backing off", "attempt_started_at", started.UTC())
			// Deterministic: a process that died on this country (most likely
			// an OOM kill) would die on it again.
			l.recordFailureAt(ctx, elog, e, errors.New(msg), started, false)
			h := e.Hash()
			src.FailedEntrySHA256, src.FailedAt, src.FailedTransient = &h, &started, false
		}
		// A transient failure (network or server) waits the short window; a
		// deterministic one (checksum, size, parse, a crash mid-load) the long
		// one (task 5.1 note).
		window := l.cfg.RetryAfter
		if known && src.FailedTransient {
			window = l.cfg.TransientRetryAfter
		}
		if known && src.FailedEntrySHA256 != nil && *src.FailedEntrySHA256 == e.Hash() &&
			src.FailedAt != nil && l.now().Sub(*src.FailedAt) < window {
			res.Deferred = append(res.Deferred, e.Code)
			elog.Warn("boundary load deferred: this entry failed recently",
				"failed_at", src.FailedAt.UTC(), "transient", src.FailedTransient,
				"retry_after", src.FailedAt.Add(window).UTC())
			continue
		}

		// Skips and deferrals above cost nothing, so they are decided for every
		// entry; only starting a download is subject to the budget.
		if l.now().Sub(start) >= l.cfg.RunBudget {
			res.NotReached = append(res.NotReached, e.Code)
			continue
		}

		// The attempt marker goes in before the download; a load or a
		// recorded failure clears it, so only a process that died mid-country
		// leaves it behind. Without it the guard above cannot work, so a
		// marker that cannot be written stops this entry.
		err := renew(ctx, "before "+e.Code)
		if err == nil {
			actx, acancel := l.bound(ctx, dbCallTimeout)
			err = l.store.RecordBoundaryAttempt(actx, e.Code, e.Hash(), l.now())
			acancel()
			if err != nil {
				// Classified like the load transaction's errors: a dropped
				// connection or a deadlock here is worth the short window.
				err = dbFailure(fmt.Errorf("record boundary attempt: %w", err))
			}
		}
		if err == nil {
			err = l.loadEntry(ctx, elog, e, renew)
		}
		switch {
		case err == nil:
			res.Loaded = append(res.Loaded, e.Code)
		case errors.Is(err, ErrLeaseRenewal):
			l.clearAttempt(ctx, elog, e)
			return res, err
		case ctx.Err() != nil:
			// Shutdown mid-load is not the entry's fault: recording it would
			// hold the country back for a whole retry window, and so would
			// leaving its attempt marker.
			l.clearAttempt(ctx, elog, e)
			return res, ctx.Err()
		default:
			// Redacted before it is logged or stored (redact.go); the
			// download path is already redacted, this covers every other one.
			err = redactErr(err)
			transient := IsTransient(err)
			res.Failed = append(res.Failed, e.Code)
			elog.Error("boundary load failed", "err", err, "entry_sha256", e.Hash(), "transient", transient)
			l.recordFailure(ctx, elog, e, err, transient)
		}

		if i < len(l.manifest.Entries)-1 {
			if err := l.sleep(ctx, l.cfg.CountryPause); err != nil {
				return res, err
			}
		}
		if err := renew(ctx, "after "+e.Code); err != nil {
			return res, err
		}
	}

	if len(res.NotReached) > 0 {
		l.log.Warn("boundary load budget spent; the remaining countries are tried on the next run",
			"run_budget", l.cfg.RunBudget.String(), "not_reached", res.NotReached)
	}
	l.log.Info("boundary load complete",
		"duration_ms", l.now().Sub(start).Milliseconds(),
		"loaded", res.Loaded, "skipped", len(res.Skipped), "deferred", res.Deferred, "failed", res.Failed,
		"not_reached", res.NotReached)
	return res, nil
}

func (l *Loader) recordFailure(ctx context.Context, elog *slog.Logger, e Entry, loadErr error, transient bool) {
	l.recordFailureAt(ctx, elog, e, loadErr, l.now(), transient)
}

// clearAttempt removes the entry's attempt marker on a fresh context, for a run
// stopped by shutdown or a lost lease (neither is the entry's fault).
func (l *Loader) clearAttempt(ctx context.Context, elog *slog.Logger, e Entry) {
	rctx, cancel := l.bound(context.WithoutCancel(ctx), failureRecordTimeout)
	defer cancel()
	if err := l.store.ClearBoundaryAttempt(rctx, e.Code, e.Hash()); err != nil {
		elog.Error("boundary load attempt marker could not be cleared; the next run will back off this country", "err", err)
	}
}

// recordFailureAt records a failure dated at, which also clears the attempt marker.
func (l *Loader) recordFailureAt(ctx context.Context, elog *slog.Logger, e Entry, loadErr error, at time.Time, transient bool) {
	msg := loadErr.Error()
	if len(msg) > maxLastErrorLen {
		msg = msg[:maxLastErrorLen]
	}
	rctx, cancel := l.bound(context.WithoutCancel(ctx), failureRecordTimeout)
	defer cancel()
	if err := l.store.RecordBoundaryFailure(rctx, e.Code, e.Hash(), msg, at, transient); err != nil {
		elog.Error("boundary load failure could not be recorded; it will be retried next run", "err", err)
	}
}

// loadEntry resolves, downloads, verifies, parses and swaps one country.
// renew renews the lease (wrapping ErrLeaseRenewal on failure); it runs
// before every phase, and each phase is bounded below the lease TTL.
func (l *Loader) loadEntry(ctx context.Context, elog *slog.Logger, e Entry, renew func(context.Context, string) error) error {
	t0 := l.now()
	f, err := l.fetch(ctx, e, renew)
	if err != nil {
		return err
	}
	if f.source.ResourceID != "" {
		elog.Info("boundary download link resolved from HDX",
			"hdx_dataset", e.HDXDataset, "hdx_resource", e.HDXResource,
			"hdx_resource_id", f.source.ResourceID, "hdx_resource_last_modified", f.source.LastModified)
	}

	if err := renew(ctx, "before parsing "+e.Code); err != nil {
		return err
	}
	pctx, pcancel := l.bound(ctx, ParseTimeout)
	units, err := l.parse(pctx, f.member, e, elog)
	pcancel()
	if err != nil {
		// Stopped by ParseTimeout: a slow host more likely than a file that
		// cannot be parsed (the checksum says it is the reviewed file), so
		// the short window.
		if errors.Is(err, context.DeadlineExceeded) {
			err = &transientError{err: err}
		}
		return err
	}

	// Hold a fresh lease before writing, so the transaction never runs after
	// another instance took over.
	if err := renew(ctx, "before writing "+e.Code); err != nil {
		return err
	}

	// Two bounds: statement_timeout (server side, per statement) and a context
	// deadline over the whole transaction, both BOUNDARY_TX_TIMEOUT, so the
	// transaction as a whole stays under the lease TTL.
	txCtx, cancel := l.bound(ctx, l.cfg.TxTimeout)
	defer cancel()
	txStart := l.now()
	tx, err := l.store.BeginBoundaryLoad(txCtx, l.cfg.TxTimeout)
	if err != nil {
		return dbFailure(err)
	}
	defer func() {
		// No-op after Commit. With txCtx possibly expired, roll back on a
		// fresh context so the connection is released cleanly.
		rctx, rcancel := l.bound(context.WithoutCancel(ctx), failureRecordTimeout)
		defer rcancel()
		if rbErr := tx.Rollback(rctx); rbErr != nil {
			elog.Error("boundary load rollback failed", "err", rbErr)
		}
	}()

	replaced, err := tx.ReplaceBoundaries(txCtx, models.BoundaryReplacement{
		CountryCode: e.Code, CountryName: e.Name, Levels: e.Levels, Units: units,
	})
	if err != nil {
		return dbFailure(err)
	}
	names := append([]string{e.Name}, replaced.PreviousCountryNames...)
	reenriched, err := tx.ReenrichEvents(txCtx, e.BBox(), names)
	if err != nil {
		return dbFailure(err)
	}
	var memberName *string
	if e.Member != "" {
		memberName = &e.Member
	}
	var resourceID *string
	if f.source.ResourceID != "" {
		resourceID = &f.source.ResourceID
	}
	if err := tx.UpsertBoundarySource(txCtx, models.BoundaryLoadRecord{
		CountryCode: e.Code, CountryName: e.Name, Levels: e.Levels, Source: e.Source,
		// The link the file actually came from (for an HDX entry, the one
		// resolved in this run), cut to scheme, host and path.
		ArchiveURL: redactURL(f.source.URL), Member: memberName, MemberSHA256: e.MemberSHA256,
		EntrySHA256: e.Hash(), Vintage: e.Vintage, UnitCount: replaced.Units,
		License: e.License, Attribution: e.Attribution,
		HDXResourceID: resourceID, HDXResourceLastModified: f.source.LastModified,
	}); err != nil {
		return dbFailure(err)
	}
	if err := tx.Commit(txCtx); err != nil {
		return dbFailure(err)
	}
	txDur := l.now().Sub(txStart)

	elog.Info("boundary load committed",
		"units", replaced.Units, "events_reenriched", reenriched,
		"archive_bytes", f.archiveBytes, "member_bytes", len(f.member),
		"tx_ms", txDur.Milliseconds(), "duration_ms", l.now().Sub(t0).Milliseconds(),
		"vintage", e.Vintage, "entry_sha256", e.Hash())

	cctx, ccancel := l.bound(ctx, unnamedCountTimeout)
	unnamed, err := l.store.CountUnnamedEventsInBBox(cctx, e.BBox())
	ccancel()
	switch {
	case err != nil:
		elog.Warn("could not count events left without a country after the load", "err", err)
	case unnamed > 0:
		// Recorded for the null-country cleanup (feature-continental-coverage
		// task 5.10), which is a later PR; nothing to run yet.
		elog.Warn("events inside the country's box have no country after the load; count recorded for the null-country cleanup",
			"events_null_country", unnamed)
	default:
		elog.Info("no events inside the country's box are left without a country", "events_null_country", 0)
	}
	return nil
}

// fetched is one entry's verified member, the size of the archive it came in
// and where it was downloaded from.
type fetched struct {
	member       []byte
	archiveBytes int
	source       resolvedSource
}

// fetchMember resolves the entry's download link (resolve.go), downloads the
// archive and returns the verified member, without renewing a lease.
func (l *Loader) fetchMember(ctx context.Context, e Entry) (fetched, error) {
	return l.fetch(ctx, e, func(context.Context, string) error { return nil })
}

// fetch renews the lease, resolves the link (HDXAPITimeout), renews again and
// downloads it (DownloadTimeout).
func (l *Loader) fetch(ctx context.Context, e Entry, renew func(context.Context, string) error) (fetched, error) {
	if err := renew(ctx, "before resolving "+e.Code); err != nil {
		return fetched{}, err
	}
	src, err := l.resolveSource(ctx, e)
	if err != nil {
		return fetched{}, err
	}
	if err := renew(ctx, "before downloading "+e.Code); err != nil {
		return fetched{}, err
	}
	dctx, cancel := l.bound(ctx, l.cfg.DownloadTimeout)
	defer cancel()
	member, archiveBytes, err := l.download(dctx, e, src.URL)
	if err != nil {
		return fetched{}, err
	}
	return fetched{member: member, archiveBytes: archiveBytes, source: src}, nil
}

// download fetches link through the size cap and the https-only redirect
// policy and returns the member, verified against member_sha256, and the
// archive size.
func (l *Loader) download(dctx context.Context, e Entry, link string) ([]byte, int, error) {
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
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil {
		// A body cut off mid-download: the connection, not the file.
		err = fmt.Errorf("read boundary archive: %w", redactErr(err))
		if transientNetworkError(err) {
			err = &transientError{err: err}
		}
		return nil, 0, err
	}
	if int64(len(body)) > maxBytes {
		return nil, 0, fmt.Errorf("%w: more than %d bytes", ErrArchiveTooLarge, maxBytes)
	}

	member := body
	if e.Member != "" {
		member, err = extractMember(body, e.Member, maxBytes)
		if err != nil {
			return nil, 0, err
		}
	}
	sum := sha256.Sum256(member)
	if got := hex.EncodeToString(sum[:]); got != e.MemberSHA256 {
		return nil, 0, fmt.Errorf("%w: %s: manifest %s, downloaded %s", ErrChecksumMismatch, memberLabel(e, link), e.MemberSHA256, got)
	}
	return member, len(body), nil
}

func memberLabel(e Entry, link string) string {
	if e.Member != "" {
		return e.Member
	}
	return redactURL(link)
}

// extractMember reads exactly one named member; nothing else in the archive is
// decompressed.
func extractMember(archive []byte, name string, maxBytes int64) ([]byte, error) {
	zr, err := zip.NewReader(bytes.NewReader(archive), int64(len(archive)))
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
		data, err := io.ReadAll(io.LimitReader(rc, maxBytes+1))
		if err != nil {
			return nil, fmt.Errorf("read boundary member %s: %w", name, err)
		}
		if int64(len(data)) > maxBytes {
			return nil, fmt.Errorf("%w: member %s", ErrArchiveTooLarge, name)
		}
		return data, nil
	}
	return nil, fmt.Errorf("%w: %s", ErrMemberNotFound, name)
}
