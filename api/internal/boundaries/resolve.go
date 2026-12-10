package boundaries

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Resolving an HDX entry's download link (decided 2026-12-10, amending P7:
// resolve the link, pin the content). Every HDX COD-AB refresh (2026-11-23,
// 2026-12-08) replaces the dataset's zip with a new resource, whose id is part
// of its download link, so a pinned link goes 404 at the next refresh. The
// loader asks HDX's package_show for the dataset's resource of the manifest's
// name and downloads whatever link it has now; member_sha256 still pins the
// content, so a refresh that changes the ADM1 file still fails loudly and is
// fixed by re-pinning the manifest after review.

// Resolution failures. Each is deterministic: asking again gives the same
// answer until HDX or the manifest changes. Timeouts, connection errors and
// HTTP 5xx, 429, 408 or 202 from the API are transient instead (transient.go).
var (
	// ErrHDXDatasetNotFound: HDX has no dataset of that name (HTTP 404), or
	// answered for a dataset of another name.
	ErrHDXDatasetNotFound = errors.New("HDX dataset not found")
	// ErrHDXResourceNotFound: the dataset has no resource named hdx_resource.
	ErrHDXResourceNotFound = errors.New("HDX resource not found in the dataset")
	// ErrHDXResourceAmbiguous: more than one resource has that name.
	ErrHDXResourceAmbiguous = errors.New("HDX dataset has more than one resource of that name")
	// ErrHDXInsecureURL: the resource's link is not an https URL.
	ErrHDXInsecureURL = errors.New("HDX resource link is not https")
	// ErrHDXBadAnswer: package_show answered with something unusable (not
	// JSON, success false, larger than MaxHDXAPIBytes, another HTTP status).
	ErrHDXBadAnswer = errors.New("HDX package_show answer is not usable")
)

const hdxPackageShowPath = "/api/3/action/package_show"

// resolvedSource is where an entry's file was downloaded from. For an HDX
// entry ResourceID and LastModified record which resource the link belonged
// to (provenance, boundary_sources.hdx_resource_id and
// hdx_resource_last_modified); a fixed archive_url has neither.
type resolvedSource struct {
	URL          string
	ResourceID   string
	LastModified *time.Time
}

type hdxPackage struct {
	Success bool `json:"success"`
	Result  struct {
		Name      string `json:"name"`
		Resources []struct {
			ID           string `json:"id"`
			Name         string `json:"name"`
			URL          string `json:"url"`
			LastModified string `json:"last_modified"`
		} `json:"resources"`
	} `json:"result"`
}

// resolveSource returns the link to download e from: archive_url for a
// geoBoundaries entry, the current link of the named HDX resource otherwise.
func (l *Loader) resolveSource(ctx context.Context, e Entry) (resolvedSource, error) {
	if e.Source != SourceHDXCODAB {
		return resolvedSource{URL: e.ArchiveURL}, nil
	}
	return l.resolveHDX(ctx, e.HDXDataset, e.HDXResource)
}

func (l *Loader) resolveHDX(ctx context.Context, dataset, resource string) (resolvedSource, error) {
	fail := func(format string, args ...any) (resolvedSource, error) {
		return resolvedSource{}, fmt.Errorf("resolve HDX dataset %s resource %s: "+format, append([]any{dataset, resource}, args...)...)
	}
	base := strings.TrimRight(l.cfg.HDXAPIBase, "/")
	if !strings.HasPrefix(base, "https://") {
		return fail("%w: API base %q is not https", ErrHDXBadAnswer, base)
	}
	actx, cancel := l.bound(ctx, HDXAPITimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(actx, http.MethodGet,
		base+hdxPackageShowPath+"?id="+url.QueryEscape(dataset), nil)
	if err != nil {
		return fail("build request: %w", err)
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "application/json")
	resp, err := l.client.Do(req)
	if err != nil {
		err = redactErr(err)
		if transientNetworkError(err) {
			return resolvedSource{}, &transientError{err: fmt.Errorf("resolve HDX dataset %s resource %s: %w", dataset, resource, err)}
		}
		return fail("%w", err)
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusOK:
	case transientStatus(resp.StatusCode):
		return resolvedSource{}, &transientError{err: fmt.Errorf("resolve HDX dataset %s resource %s: package_show HTTP %d", dataset, resource, resp.StatusCode)}
	case resp.StatusCode == http.StatusNotFound:
		return fail("%w (package_show HTTP 404)", ErrHDXDatasetNotFound)
	default:
		return fail("%w: package_show HTTP %d", ErrHDXBadAnswer, resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, MaxHDXAPIBytes+1))
	if err != nil {
		err = redactErr(err)
		if transientNetworkError(err) {
			return resolvedSource{}, &transientError{err: fmt.Errorf("resolve HDX dataset %s resource %s: read package_show: %w", dataset, resource, err)}
		}
		return fail("read package_show: %w", err)
	}
	if len(body) > MaxHDXAPIBytes {
		return fail("%w: more than %d bytes", ErrHDXBadAnswer, MaxHDXAPIBytes)
	}
	// A 200 that is not JSON at all is a maintenance or CDN page, not HDX's
	// answer about the dataset: transient (review of the HDX re-pin PR). JSON
	// of the wrong shape is HDX's answer and stays deterministic.
	if !json.Valid(body) {
		return resolvedSource{}, &transientError{err: fmt.Errorf("resolve HDX dataset %s resource %s: %w: not JSON", dataset, resource, ErrHDXBadAnswer)}
	}
	var pkg hdxPackage
	if err := json.Unmarshal(body, &pkg); err != nil {
		return fail("%w: %v", ErrHDXBadAnswer, err)
	}
	if !pkg.Success {
		return fail("%w: success is false", ErrHDXBadAnswer)
	}
	// package_show also answers to a dataset's id; the manifest names it, so
	// any other name means the manifest is not asking about what it thinks.
	if pkg.Result.Name != dataset {
		return fail("%w: package_show answered for %q", ErrHDXDatasetNotFound, pkg.Result.Name)
	}

	matches := 0
	var found resolvedSource
	for _, r := range pkg.Result.Resources {
		if r.Name != resource {
			continue
		}
		matches++
		found = resolvedSource{URL: r.URL, ResourceID: r.ID, LastModified: parseHDXTime(r.LastModified)}
	}
	switch {
	case matches == 0:
		names := make([]string, 0, len(pkg.Result.Resources))
		for _, r := range pkg.Result.Resources {
			names = append(names, r.Name)
		}
		return fail("%w (resources: %s)", ErrHDXResourceNotFound, strings.Join(names, ", "))
	case matches > 1:
		return fail("%w (%d resources)", ErrHDXResourceAmbiguous, matches)
	}
	u, err := url.Parse(found.URL)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return fail("%w: %s", ErrHDXInsecureURL, redactURL(found.URL))
	}
	return found, nil
}

// parseHDXTime reads HDX's last_modified, which is UTC without a zone
// ("2026-12-08T02:06:06.979271"). Anything else is not recorded: provenance,
// not a reason to fail a load.
func parseHDXTime(s string) *time.Time {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	for _, layout := range []string{"2006-01-02T15:04:05.999999999", time.RFC3339Nano} {
		if t, err := time.Parse(layout, s); err == nil {
			t = t.UTC()
			return &t
		}
	}
	return nil
}
