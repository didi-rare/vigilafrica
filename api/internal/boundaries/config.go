package boundaries

import (
	"context"
	"log/slog"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"vigilafrica/api/internal/models"
)

// Config holds the loader's operational settings (spec §2). Every field has a
// safe default (developers-go.md §2.3).
type Config struct {
	// RetryAfter: an entry that failed is not downloaded again before this has
	// passed (BOUNDARY_RETRY_HOURS, default 24).
	RetryAfter time.Duration
	// TransientRetryAfter: an entry whose last failure was transient (a
	// download timeout, connection reset, DNS failure, HTTP 5xx or 429) is
	// retried after this instead (BOUNDARY_TRANSIENT_RETRY_MINUTES, default
	// 60). Once ingestion follows the loaded boundaries, a country that never
	// loaded is not ingested, so one HDX blip must not cost it a whole day.
	TransientRetryAfter time.Duration
	// MaxArchiveBytes caps a downloaded archive, which is streamed to a
	// temporary file in TempDir, not held in memory (task 4.6)
	// (BOUNDARY_MAX_ARCHIVE_BYTES, default 512 MiB; DR Congo's whole zip is
	// 333,495,819 bytes and Burundi's 149,946,857, 2026-12-10). It is a disk
	// cap: one archive is on disk at a time.
	MaxArchiveBytes int64
	// MaxMemberBytes caps the one member read back into memory and parsed
	// (BOUNDARY_MAX_MEMBER_BYTES, default 128 MiB).
	MaxMemberBytes int64
	// TempDir is where archives are streamed (BOUNDARY_TMP_DIR, default
	// os.TempDir()). In the containers it is a disk-backed volume: /tmp there
	// is tmpfs, whose pages count against the container's memory limit.
	TempDir string
	// TxTimeout bounds each country's load transaction
	// (BOUNDARY_TX_TIMEOUT, Go duration, default 2m; at most MaxTxTimeout,
	// 4m25s under the 5-minute lease).
	TxTimeout time.Duration
	// CountryPause is the pause between attempted countries
	// (BOUNDARY_COUNTRY_PAUSE_MS, default 1000, at most MaxCountryPause). It
	// comes right after the renewal that closes a country.
	CountryPause time.Duration
	// RunBudget bounds one run's loading (BOUNDARY_RUN_BUDGET, Go duration,
	// default 20m, at most MaxRunBudget). Once it is spent no further entry is
	// started; entries not reached are not failures and are tried on the next
	// run. The entry in flight finishes, so a run can last up to RunBudget plus
	// one entry (MaxEntryDuration, about 7 minutes at the defaults).
	RunBudget time.Duration
	// DownloadTimeout bounds downloading one archive (resolving an HDX link is
	// bounded separately by HDXAPITimeout). Not an env var: 3 minutes, under the 5-minute lease TTL, and the lease is
	// renewed again before the transaction starts.
	DownloadTimeout time.Duration
	// HDXAPIBase is where an hdx-cod-ab entry's download link is resolved:
	// <HDXAPIBase>/api/3/action/package_show?id=<hdx_dataset>. Not an env var:
	// https://data.humdata.org; tests point it at a local server. Must be
	// https.
	HDXAPIBase string
}

// Defaults.
const (
	DefaultRetryAfter      = 24 * time.Hour
	DefaultTransientRetry  = 60 * time.Minute
	DefaultMaxArchiveBytes = 512 << 20
	DefaultMaxMemberBytes  = 128 << 20
	DefaultTxTimeout       = 2 * time.Minute
	DefaultCountryPause    = time.Second
	DefaultDownloadTimeout = 3 * time.Minute
	DefaultRunBudget       = 20 * time.Minute
	DefaultHDXAPIBase      = "https://data.humdata.org"
	// HDXAPITimeout bounds the package_show call that resolves an HDX
	// entry's download link.
	HDXAPITimeout = 30 * time.Second
	// ParseTimeout bounds parsing one member, which checks for it between
	// features. South Africa's 20 MB member parses in well under a second.
	ParseTimeout = time.Minute
	// MaxCountryPause bounds BOUNDARY_COUNTRY_PAUSE_MS: the pause sits
	// between two renewals, so it must stay far inside the lease TTL.
	MaxCountryPause = time.Minute
	// MaxHDXAPIBytes caps a package_show answer. Nigeria's, with four
	// resources, is about 22 kB (2026-12-10).
	MaxHDXAPIBytes = 2 << 20
	// MaxRunBudget keeps a run's worst case (budget plus one entry, about 35
	// minutes) well inside the 2-hour staleness watchdog
	// (ALERT_STALENESS_THRESHOLD_HOURS) even when the previous successful
	// ingestion finished an hourly interval earlier.
	MaxRunBudget = 30 * time.Minute
)

// MaxRunDuration is the longest one run's boundary loading can last: the run
// budget, then the entry in flight (download, transaction, the post-commit
// count) and a pause.
func (c Config) MaxRunDuration() time.Duration {
	return c.RunBudget + MaxEntryDuration(c)
}

// MaxEntryDuration is the longest one entry can take once started: the
// attempt marker, resolving the link, the download, parsing, the transaction,
// then either the post-commit count or the rollback and the recorded failure,
// and the pause. Each phase is separately bounded under the lease TTL and
// starts after a renewal.
func MaxEntryDuration(c Config) time.Duration {
	return dbCallTimeout + HDXAPITimeout + c.DownloadTimeout + ParseTimeout + c.TxTimeout +
		max(unnamedCountTimeout, txRollbackTimeout+failureRecordTimeout) + c.CountryPause
}

// MaxTxTimeout is the largest BOUNDARY_TX_TIMEOUT a lease of leaseTTL allows:
// after the renewal that precedes the transaction come the transaction, its
// rollback and the recorded failure, then the next renewal (a database call),
// all before the lease could lapse (review of the HDX re-pin PR).
func MaxTxTimeout(leaseTTL time.Duration) time.Duration {
	return leaseTTL - txRollbackTimeout - failureRecordTimeout - dbCallTimeout
}

// DefaultConfig returns the defaults above.
func DefaultConfig() Config {
	return Config{
		RetryAfter:          DefaultRetryAfter,
		TransientRetryAfter: DefaultTransientRetry,
		MaxArchiveBytes:     DefaultMaxArchiveBytes,
		MaxMemberBytes:      DefaultMaxMemberBytes,
		TxTimeout:           DefaultTxTimeout,
		CountryPause:        DefaultCountryPause,
		DownloadTimeout:     DefaultDownloadTimeout,
		RunBudget:           DefaultRunBudget,
		HDXAPIBase:          DefaultHDXAPIBase,
	}
}

// ConfigFromEnv reads BOUNDARY_LOADER_ENABLED (default true) and the settings
// above through getenv. Like the server's other operational variables, an
// invalid value is logged and replaced by its default rather than stopping
// the server. leaseTTL is the scheduler lease's TTL; BOUNDARY_TX_TIMEOUT must
// be below it.
func ConfigFromEnv(getenv func(string) string, leaseTTL time.Duration, log *slog.Logger) (enabled bool, cfg Config) {
	if log == nil {
		log = slog.Default()
	}
	cfg = DefaultConfig()
	invalid := func(key, value string, def any) {
		log.Warn("invalid boundary loader env var; using default", "key", key, "value", value, "default", def)
	}

	enabled = true
	if v := strings.TrimSpace(getenv("BOUNDARY_LOADER_ENABLED")); v != "" {
		if b, err := strconv.ParseBool(v); err == nil {
			enabled = b
		} else {
			invalid("BOUNDARY_LOADER_ENABLED", v, true)
		}
	}
	if v := strings.TrimSpace(getenv("BOUNDARY_RETRY_HOURS")); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			cfg.RetryAfter = time.Duration(n) * time.Hour
		} else {
			invalid("BOUNDARY_RETRY_HOURS", v, 24)
		}
	}
	if v := strings.TrimSpace(getenv("BOUNDARY_TRANSIENT_RETRY_MINUTES")); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			cfg.TransientRetryAfter = time.Duration(n) * time.Minute
		} else {
			invalid("BOUNDARY_TRANSIENT_RETRY_MINUTES", v, 60)
		}
	}
	if v := strings.TrimSpace(getenv("BOUNDARY_MAX_ARCHIVE_BYTES")); v != "" {
		if n, err := strconv.ParseInt(v, 10, 64); err == nil && n > 0 {
			cfg.MaxArchiveBytes = n
		} else {
			invalid("BOUNDARY_MAX_ARCHIVE_BYTES", v, DefaultMaxArchiveBytes)
		}
	}
	if v := strings.TrimSpace(getenv("BOUNDARY_MAX_MEMBER_BYTES")); v != "" {
		if n, err := strconv.ParseInt(v, 10, 64); err == nil && n > 0 {
			cfg.MaxMemberBytes = n
		} else {
			invalid("BOUNDARY_MAX_MEMBER_BYTES", v, DefaultMaxMemberBytes)
		}
	}
	if v := strings.TrimSpace(getenv("BOUNDARY_TMP_DIR")); v != "" {
		if filepath.IsAbs(v) {
			cfg.TempDir = v
		} else {
			invalid("BOUNDARY_TMP_DIR", v, "os.TempDir()")
		}
	}
	if v := strings.TrimSpace(getenv("BOUNDARY_TX_TIMEOUT")); v != "" {
		if d, err := time.ParseDuration(v); err == nil && d > 0 && d <= MaxTxTimeout(leaseTTL) {
			cfg.TxTimeout = d
		} else {
			log.Warn("BOUNDARY_TX_TIMEOUT must be positive and at most the lease TTL less the rollback, the failure record and the next renewal",
				"value", v, "max", MaxTxTimeout(leaseTTL).String())
			invalid("BOUNDARY_TX_TIMEOUT", v, DefaultTxTimeout.String())
		}
	}
	if v := strings.TrimSpace(getenv("BOUNDARY_RUN_BUDGET")); v != "" {
		if d, err := time.ParseDuration(v); err == nil && d > 0 && d <= MaxRunBudget {
			cfg.RunBudget = d
		} else {
			invalid("BOUNDARY_RUN_BUDGET", v, DefaultRunBudget.String())
		}
	}
	if v := strings.TrimSpace(getenv("BOUNDARY_COUNTRY_PAUSE_MS")); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 0 && time.Duration(n)*time.Millisecond <= MaxCountryPause {
			cfg.CountryPause = time.Duration(n) * time.Millisecond
		} else {
			invalid("BOUNDARY_COUNTRY_PAUSE_MS", v, 1000)
		}
	}
	return enabled, cfg
}

// Status computes the /health `boundaries` object from boundary_sources.
func (m *Manifest) Status(sources map[string]models.BoundarySource) models.BoundaryStatus {
	st := models.BoundaryStatus{Failed: make([]string, 0), NotIngested: make([]string, 0), ManifestSHA256: m.Checksum()}
	for _, e := range m.Entries {
		src, ok := sources[e.Code]
		if !ok {
			continue
		}
		loaded := src.EntrySHA256 != nil && src.ReenrichedAt != nil
		if loaded {
			st.Loaded++
		}
		// A failure of the current entry is stale once that same entry is
		// loaded: the loader never re-attempts a loaded entry, so the only way
		// to get both is a commit whose acknowledgement was lost (the server
		// committed, the loader saw an error and recorded a failure after it).
		currentLoaded := loaded && *src.EntrySHA256 == e.Hash()
		if src.FailedEntrySHA256 != nil && *src.FailedEntrySHA256 == e.Hash() && !currentLoaded {
			st.Failed = append(st.Failed, e.Code)
		}
	}
	return st
}

// sourceLister is the part of database.BoundaryRepository the status needs.
type sourceLister interface {
	ListBoundarySources(ctx context.Context) (map[string]models.BoundarySource, error)
}

// statusStore is what the /health `boundaries` object reads: boundary_sources
// and which countries have ADM1 rows.
type statusStore interface {
	sourceLister
	ADM1Lister
}

// StatusReporter serves the /health `boundaries` object.
type StatusReporter struct {
	manifest *Manifest
	store    statusStore
	tempDir  func() string
}

// WithTempDirCheck adds the loader's verdict on BOUNDARY_TMP_DIR
// (Loader.TempDirProblem) as boundaries.temp_dir_error.
func (r *StatusReporter) WithTempDirCheck(problem func() string) *StatusReporter {
	r.tempDir = problem
	return r
}

// NewStatusReporter builds a reporter over the manifest, boundary_sources and
// admin_boundaries.
func NewStatusReporter(m *Manifest, store statusStore) *StatusReporter {
	return &StatusReporter{manifest: m, store: store}
}

// BoundaryStatus implements handlers.BoundaryStatusSource.
func (r *StatusReporter) BoundaryStatus(ctx context.Context) (*models.BoundaryStatus, error) {
	sources, err := r.store.ListBoundarySources(ctx)
	if err != nil {
		return nil, err
	}
	adm1, err := r.store.ListADM1CountryCodes(ctx)
	if err != nil {
		return nil, err
	}
	st := r.manifest.Status(sources)
	st.NotIngested = r.manifest.NotIngested(codeSet(adm1))
	if r.tempDir != nil {
		st.TempDirError = r.tempDir()
	}
	return &st, nil
}
