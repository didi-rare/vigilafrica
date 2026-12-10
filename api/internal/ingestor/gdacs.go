package ingestor

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"
)

// GDACS geometry resolution (openspec/changes/fix-eonet-polygon-transposition).
//
// EONET republishes GDACS polygons with latitude and longitude reversed, so a
// Cameroonian flood was stored inside Kwara State, Nigeria. GDACS is upstream of
// EONET, so it is the origin rather than a second opinion.
//
// ⚠️ We resolve rather than reverse. Blanket-swapping is correct today and
// silently corrupts everything the moment EONET repairs the feed.
//
// ⚠️ The EPISODE is load-bearing, and getting it wrong substitutes a different
// disaster rather than correcting one. GDACS events move: 1104105 ran 13 Aug to
// 4 Sep over five episodes in different parts of Nigeria. EONET publishes ONE of
// them — for that event, episode 2 in the north — while the event-level endpoint
// returns episode 5, ~700km away in the Niger Delta. Taking the event-level
// centroid would therefore relocate the flood, not fix it. We match the episode
// whose vertex count equals EONET's and verify the axes are genuinely reversed
// before trusting it.

var gdacsHTTPClient = &http.Client{
	Timeout: gdacsRequestTimeout,
	// ⚠️ Pin the origin. Go follows cross-host redirects by default, so without
	// this the host allowlist below would validate the URL we were GIVEN while the
	// request ended up somewhere else entirely.
	CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	},
}

// Base URLs are vars, not consts, so tests can point them at an httptest server —
// the same seam pattern as eonetURL.
//
// ⚠️ The host allowlist validates the URL we were given; these constants are the
// hosts we actually call. Keeping them separate is the point: an upstream value
// can influence WHICH EVENT is fetched, never WHICH HOST.
var (
	gdacsEventDataURL = "https://www.gdacs.org/gdacsapi/api/events/geteventdata"
	gdacsGeometryURL  = "https://www.gdacs.org/gdacsapi/api/polygons/getgeometry"
)

const (
	maxGDACSResponseBytes = 4 << 20 // 4 MiB — flood polygons run to thousands of vertices
	// maxGDACSEpisodes bounds episode enumeration. GDACS numbers episodes from 1
	// and the event payload declares how many exist; this is a backstop against a
	// malformed count turning one event into unbounded requests. The
	// per-country request and wall-clock budgets are what actually bound
	// outbound work.
	//
	// ⚠️ It was 20, and real events exceed that: GDACS flood 1104053 (Italy)
	// declared 34 episodes on 2026-10-03. With fix-gdacs-degraded-run-status a
	// truncated scan counts as incomplete, so a cap below real episode counts
	// would mark such an event degraded on every run for its whole lifetime
	// (independent review, PR #280, round 2). A declared count above 100 is
	// treated as malformed: the scan stops there and is reported incomplete.
	maxGDACSEpisodes = 100
)

// gdacsEventTypes is a real allowlist of GDACS hazard codes. A bare `[A-Z]{2}`
// pattern accepts anything two letters, including "ZZ", which made the previous
// "event types we accept" comment false.
var gdacsEventTypes = map[string]bool{
	"FL": true, // flood
	"EQ": true, // earthquake
	"TC": true, // tropical cyclone
	"DR": true, // drought
	"VO": true, // volcano
	"WF": true, // wildfire
	"TS": true, // tsunami
}

var gdacsEventIDRe = regexp.MustCompile(`^[0-9]{1,12}$`)

type gdacsReference struct {
	EventType string
	EventID   string
}

// GDACSGeometry is an authoritative geometry resolved from GDACS.
type GDACSGeometry struct {
	GeoJSON   string // polygon in correct [lon, lat] order
	Lon, Lat  float64
	EpisodeID int
	Vertices  int
	// Transposed records whether GDACS's ring had to be read as the transpose of
	// EONET's to correspond. False means upstream agreed — which is what a repaired
	// EONET feed would look like.
	Transposed bool
}

// parseGDACSReference pulls the event type and id out of a GDACS report URL.
//
// ⚠️ The URL originates in upstream data and is NEVER fetched. Only the two
// validated components are used, against a constant base URL.
func parseGDACSReference(sourceURL string) (gdacsReference, bool) {
	parsed, err := url.Parse(strings.TrimSpace(sourceURL))
	if err != nil || parsed.Scheme != "https" {
		return gdacsReference{}, false
	}
	host := strings.ToLower(parsed.Hostname())
	if host != "gdacs.org" && !strings.HasSuffix(host, ".gdacs.org") {
		return gdacsReference{}, false
	}

	q := parsed.Query()
	ref := gdacsReference{
		EventType: strings.ToUpper(strings.TrimSpace(q.Get("eventtype"))),
		EventID:   strings.TrimSpace(q.Get("eventid")),
	}
	if !gdacsEventTypes[ref.EventType] || !gdacsEventIDRe.MatchString(ref.EventID) {
		return gdacsReference{}, false
	}
	return ref, true
}

// fetchOutcome classifies one GDACS request. The distinction exists for run
// health (fix-gdacs-degraded-run-status): "GDACS does not know this event" is a
// data fact, while "GDACS could not answer" is an outage that must not be
// reported as a healthy run.
type fetchOutcome int

const (
	fetchOK       fetchOutcome = iota
	fetchNotFound              // GDACS answered 404: it does not know this event/episode
	fetchUpstream              // no usable answer: budget, transport, timeout, 5xx/429/redirect, bad body
)

func gdacsGetJSON(ctx context.Context, budget *RunBudget, reqURL string, into interface{}) fetchOutcome {
	// Spend here, not per resolution: one resolution can issue up to
	// 1 + maxGDACSEpisodes requests, so counting resolutions understated the real
	// outbound volume by more than an order of magnitude.
	if !budget.spend() {
		return fetchUpstream
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
	if err != nil {
		return fetchUpstream
	}
	resp, err := gdacsHTTPClient.Do(req)
	if err != nil {
		return fetchUpstream
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return fetchNotFound
	}
	// ErrUseLastResponse surfaces the redirect itself, which is not a usable body.
	if resp.StatusCode != http.StatusOK {
		return fetchUpstream
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxGDACSResponseBytes))
	if err != nil {
		return fetchUpstream
	}
	if json.Unmarshal(body, into) != nil {
		return fetchUpstream
	}
	return fetchOK
}

type gdacsEventData struct {
	// Pointer on purpose: a 200 whose body lacks "properties" (`{}`, null, a
	// maintenance envelope) is NOT an answer that the event has no episodes. It
	// must classify as upstream, not as a refusal (independent review, PR #280).
	Properties *struct {
		// Pointer, and Episodes left nil when absent: `{"properties":{}}` must not
		// read as an explicit "zero episodes" answer (independent review, round 2).
		EpisodeID *int `json:"episodeid"`
		Episodes  []struct {
			Details string `json:"details"`
		} `json:"episodes"`
	} `json:"properties"`
}

type gdacsFeatureCollection struct {
	// nil when "features" is absent or null; an explicit [] decodes to an empty
	// non-nil slice. Only the latter is GDACS saying "no geometry here".
	Features []struct {
		Properties struct {
			Class     string `json:"Class"`
			EpisodeID int    `json:"episodeid"`
		} `json:"properties"`
		// Raw, not a struct: a Feature's geometry MAY be JSON null (RFC 7946
		// §3.2), which decodes into a zero struct indistinguishable from a
		// missing or malformed one. The three are classified differently below
		// (independent review, PR #280, round 7).
		Geometry json.RawMessage `json:"geometry"`
	} `json:"features"`
}

// ResolveGDACSPolygon finds the GDACS episode whose affected-area polygon matches
// the EONET geometry, and returns it in correct axis order.
//
// wantVertices is the vertex count of the EONET polygon. Matching on it pins the
// episode; without that we would silently swap in a different footprint.
//
// Returns ok=false whenever the geometry cannot be established with confidence.
// ⚠️ The caller MUST NOT fall back to the EONET geometry — that is the transposed
// data this exists to reject.
func ResolveGDACSPolygon(ctx context.Context, sourceURL string, eonet [][2]float64) (GDACSGeometry, bool) {
	geom, failure := resolveGDACSPolygon(ctx, nil, sourceURL, eonet)
	return geom, failure == resolveOK
}

// resolveFailure says WHY a resolution did not produce a geometry.
//
// ⚠️ The two failure kinds must never be conflated (fix-gdacs-degraded-run-status):
//
//   - resolveUnverifiable — GDACS answered (or the reference is unusable) and no
//     single polygon matches. This is the fail-closed refusal working as designed;
//     counting it as an outage would keep a run degraded forever over one
//     genuinely unmatchable flood.
//   - resolveUpstream — GDACS could not give a complete answer. This is the
//     outage that used to be invisible: the event is skipped exactly as before,
//     but the run is now reported degraded instead of success.
type resolveFailure int

const (
	resolveOK resolveFailure = iota
	resolveUnverifiable
	resolveUpstream
)

func (f resolveFailure) String() string {
	switch f {
	case resolveOK:
		return "ok"
	case resolveUnverifiable:
		return "unverifiable"
	case resolveUpstream:
		return "upstream"
	}
	return "unknown"
}

// failureFor maps a non-OK fetch outcome onto a resolution failure.
func failureFor(o fetchOutcome) resolveFailure {
	if o == fetchNotFound {
		return resolveUnverifiable
	}
	return resolveUpstream
}

// resolveGDACSPolygon is the budgeted implementation. A nil budget means
// unbounded, which is only used by tests that exercise resolution directly.
func resolveGDACSPolygon(ctx context.Context, budget *RunBudget, sourceURL string, eonet [][2]float64) (GDACSGeometry, resolveFailure) {
	ref, valid := parseGDACSReference(sourceURL)
	if !valid || len(eonet) == 0 {
		return GDACSGeometry{}, resolveUnverifiable
	}
	wantVertices := len(eonet)

	var event gdacsEventData
	if o := gdacsGetJSON(ctx, budget, fmt.Sprintf("%s?eventtype=%s&eventid=%s",
		gdacsEventDataURL, url.QueryEscape(ref.EventType), url.QueryEscape(ref.EventID)), &event); o != fetchOK {
		return GDACSGeometry{}, failureFor(o)
	}
	if event.Properties == nil || (event.Properties.Episodes == nil && event.Properties.EpisodeID == nil) {
		// No properties, or properties carrying neither episode field: not an
		// answer. Only an explicit episodes:[] or episodeid:0 is GDACS saying
		// "nothing here".
		return GDACSGeometry{}, resolveUpstream
	}

	// incomplete records whether the scan saw fewer than all episodes. "No
	// episode matched" is only a refusal if we actually saw every episode; from a
	// partial view it is an outage, because the matching ring may be the one we
	// missed.
	incomplete := false

	episodes := len(event.Properties.Episodes)
	if episodes == 0 && event.Properties.EpisodeID != nil {
		episodes = *event.Properties.EpisodeID
	}
	if episodes <= 0 {
		return GDACSGeometry{}, resolveUnverifiable
	}
	if episodes > maxGDACSEpisodes {
		// Scanning stops at the cap, so episodes beyond it are never seen. That is
		// a partial view by construction (independent review, PR #280).
		episodes = maxGDACSEpisodes
		incomplete = true
	}

	// ⚠️ Collect ALL candidates rather than returning the first match. If two
	// episodes both correspond, the geometry is ambiguous and we cannot say which
	// one EONET published — resolving to either would be a guess, and a guess here
	// relocates a disaster.
	var candidates []GDACSGeometry

	for ep := 1; ep <= episodes; ep++ {
		// Respect cancellation between episodes: this loop is network-bound and
		// sits inside a scheduled run with a bounded lease (§3.6).
		if ctx.Err() != nil {
			// The country budget's deadline (or the run itself) ended the scan early.
			return GDACSGeometry{}, resolveUpstream
		}

		var fc gdacsFeatureCollection
		switch gdacsGetJSON(ctx, budget, fmt.Sprintf("%s?eventtype=%s&eventid=%s&episodeid=%d",
			gdacsGeometryURL, url.QueryEscape(ref.EventType), url.QueryEscape(ref.EventID), ep), &fc) {
		case fetchOK:
			if fc.Features == nil {
				// A 200 with no "features" key is not an answer for this episode.
				incomplete = true
				continue
			}
		case fetchNotFound:
			continue // GDACS answered: this episode has no geometry
		default:
			incomplete = true
			continue
		}

		for _, f := range fc.Features {
			// A feature missing EITHER discriminator is not a GDACS feature we can
			// classify — an error envelope, a broken proxy, or a schema change —
			// and so is not an answer for this episode: the scan is incomplete.
			// Round 4 required both to be missing, which let {"Class":"Poly_Affected"}
			// without a geometry type pass as a valid non-match (independent review,
			// PR #280, round 5).
			geomRaw := bytes.TrimSpace(f.Geometry)
			if len(geomRaw) == 0 {
				// "geometry" is a required Feature member (RFC 7946 §3.2); absent
				// means this is not a Feature we can classify.
				incomplete = true
				continue
			}
			if string(geomRaw) == "null" {
				// Explicit null geometry is a VALID Feature with no geometry: a
				// complete answer that cannot match (RFC 7946 §3.2). Round 6 read it
				// as a zero struct and called it an outage, which would have kept
				// every run degraded for one unlocated feature (round 7).
				continue
			}
			var geom struct {
				Type        string          `json:"type"`
				Coordinates json.RawMessage `json:"coordinates"`
			}
			if json.Unmarshal(geomRaw, &geom) != nil {
				// A geometry that is neither null nor an object (a string, a
				// number, an array): malformed, not seen.
				incomplete = true
				continue
			}
			if f.Properties.Class == "" || geom.Type == "" {
				incomplete = true
				continue
			}
			if f.Properties.Class != "Poly_Affected" || geom.Type != "Polygon" {
				continue // a real feature of another class or shape: a valid non-match
			}
			var coords []interface{}
			if json.Unmarshal(geom.Coordinates, &coords) != nil || coords == nil {
				// The affected polygon is present but unreadable — or its
				// coordinates are JSON null / absent, which json.Unmarshal leaves
				// as a nil slice and which is NOT a GeoJSON coordinates array (an
				// explicit [] decodes to a non-nil empty slice and is handled
				// below). We cannot say whether it matched, so this episode was
				// not actually seen (independent review, PR #280, round 6).
				incomplete = true
				continue
			}
			if len(coords) == 0 {
				// An explicit empty coordinates array is GeoJSON's null geometry
				// (RFC 7946 §3.1): GDACS answered "no polygon" for this episode.
				// That is a complete answer and a non-match, not an outage — round 4
				// classified it upstream, which would have degraded every run for
				// as long as the answer stayed empty (round 5).
				continue
			}
			positions := collectPositions(coords)
			if len(positions) == 0 {
				// Non-empty but not positions at all: unreadable, so not seen.
				incomplete = true
				continue
			}
			if len(positions) != wantVertices || !positionsWithinWGS84(positions) {
				continue
			}
			transposed, corresponds := positionsCorrespond(eonet, positions)
			if !corresponds {
				continue
			}
			lon, lat := representativePoint(positions)
			candidates = append(candidates, GDACSGeometry{
				GeoJSON:    fmt.Sprintf(`{"type":"Polygon","coordinates":%s}`, string(geom.Coordinates)),
				Lon:        lon,
				Lat:        lat,
				EpisodeID:  ep,
				Vertices:   len(positions),
				Transposed: transposed,
			})
		}
	}

	// ⚠️ Count DISTINCT GEOMETRIES, not matching feature records. GDACS can serve
	// the same ring under more than one episode, and a feature collection can
	// repeat a feature; counting records would then report ambiguity where there
	// is none and refuse to resolve an event whose geometry is perfectly clear.
	// Genuine ambiguity — two DIFFERENT rings that both correspond — is still
	// refused, because resolving it would be a guess.
	distinct := map[string]GDACSGeometry{}
	for _, c := range candidates {
		if _, seen := distinct[c.GeoJSON]; !seen {
			distinct[c.GeoJSON] = c
		}
	}
	if incomplete {
		// ⚠️ Regardless of how many candidates were found. An unscanned or
		// unreadable episode may hold a second, DIFFERENT ring, which a complete
		// scan would have refused as ambiguous below. Resolving from a partial
		// view is a guess, and a guess here relocates a disaster — the
		// fail-closed property this resolver exists to keep. Until round 4 a
		// partial scan with exactly one candidate resolved; the proposal had
		// recorded that as an accepted gap and the independent review showed it
		// was not acceptable (independent review, PR #280, round 4).
		return GDACSGeometry{}, resolveUpstream
	}
	if len(distinct) != 1 {
		// Zero matches from a complete scan, or two DIFFERENT matching rings:
		// either way GDACS answered and the geometry cannot be established.
		return GDACSGeometry{}, resolveUnverifiable
	}
	// Prefer the lowest episode id among identical geometries, so the result is
	// deterministic rather than dependent on map iteration order.
	best := candidates[0]
	for _, c := range candidates {
		if c.EpisodeID < best.EpisodeID {
			best = c
		}
	}
	return best, resolveOK
}

// collectPositions flattens nested GeoJSON coordinate arrays into [lon, lat]
// pairs, ignoring any third dimension.
func collectPositions(v interface{}) [][2]float64 {
	arr, ok := v.([]interface{})
	if !ok || len(arr) == 0 {
		return nil
	}
	if first, isNum := arr[0].(float64); isNum {
		if len(arr) < 2 {
			return nil
		}
		second, ok2 := arr[1].(float64)
		if !ok2 {
			return nil
		}
		return [][2]float64{{first, second}}
	}
	var out [][2]float64
	for _, item := range arr {
		out = append(out, collectPositions(item)...)
	}
	return out
}

func positionsWithinWGS84(p [][2]float64) bool {
	if len(p) == 0 {
		return false
	}
	for _, c := range p {
		if c[0] < -180 || c[0] > 180 || c[1] < -90 || c[1] > 90 {
			return false
		}
	}
	return true
}

// gdacsCoordToleranceDeg is how far a single coordinate may differ and still be
// considered the same vertex.
//
// Derived, not guessed: GDACS publishes 4 decimal places, so rounding alone can
// move a coordinate by up to 5e-5 degrees. This allows 2e-4 — a 4x margin over
// that bound, about 22m. ⚠️ An earlier revision used 1e-3 (~111m), roughly 20x
// the rounding it was meant to absorb and wide enough to accept genuinely
// different vertices. Measured deltas on the two production events were 5.0e-5
// and 4.75e-5, comfortably inside this.
const gdacsCoordToleranceDeg = 2e-4

// positionsCorrespond reports whether two coordinate sequences describe the same
// geometry, and whether GDACS's had to be read as the transpose of EONET's.
//
// ⚠️ Every vertex is compared. An earlier revision compared only bounding boxes,
// which is NOT geometry identity: two different shapes can share a vertex count
// and an envelope — concave outlines, rings with holes, a square whose box is
// symmetric under transposition, or the same ring reordered. Accepting an
// envelope match would let a different episode through, which is precisely the
// defect this change exists to remove.
//
// Both orientations are accepted deliberately. Today EONET reverses the pairs so
// the transposed comparison matches; the day upstream is repaired the direct one
// will, and this keeps working unchanged. That is the property a blanket swap
// would not have.
func positionsCorrespond(eonet, gdacs [][2]float64) (transposed bool, ok bool) {
	if len(eonet) == 0 || len(eonet) != len(gdacs) {
		return false, false
	}
	near := func(a, b float64) bool {
		d := a - b
		return d < gdacsCoordToleranceDeg && d > -gdacsCoordToleranceDeg
	}

	direct, swapped := true, true
	for i := range eonet {
		if !near(eonet[i][0], gdacs[i][0]) || !near(eonet[i][1], gdacs[i][1]) {
			direct = false
		}
		if !near(eonet[i][1], gdacs[i][0]) || !near(eonet[i][0], gdacs[i][1]) {
			swapped = false
		}
		if !direct && !swapped {
			return false, false
		}
	}
	return !direct, true
}

// representativePoint returns a point that is guaranteed to lie INSIDE the
// polygon, for use as the map marker.
//
// ⚠️ It is NOT the arithmetic mean of the boundary vertices. That was the
// previous implementation and it is wrong twice over: it is weighted by how
// densely each part of the outline happens to be sampled, and for a concave
// shape — a flood along a river bend is exactly that — it can land outside the
// polygon entirely. The marker would then sit somewhere the flood is not.
//
// The approach mirrors PostGIS ST_PointOnSurface: take the horizontal line
// through the vertical middle of the shape, find where it crosses the boundary,
// and return the midpoint of the widest interior span. That point is inside the
// polygon by construction.
//
// ⚠️ The polygon remains the geometry used for spatial queries. This point is
// only a label, and callers must not treat it as the event's extent.
func representativePoint(p [][2]float64) (lon, lat float64) {
	box := positionsBBox(p)
	y := (box[1] + box[3]) / 2

	// Collect boundary crossings of the horizontal line at y.
	var xs []float64
	for i := 0; i < len(p); i++ {
		a, b := p[i], p[(i+1)%len(p)]
		if (a[1] <= y && b[1] > y) || (b[1] <= y && a[1] > y) {
			t := (y - a[1]) / (b[1] - a[1])
			xs = append(xs, a[0]+t*(b[0]-a[0]))
		}
	}
	if len(xs) < 2 {
		// Degenerate (a horizontal sliver, or a ring we could not cross cleanly).
		// The bbox centre is the best available answer and is still inside the
		// extent, which is what the marker needs.
		return (box[0] + box[2]) / 2, y
	}
	sort.Float64s(xs)

	// Interior spans of an even-odd crossing sequence are the pairs (0,1), (2,3)…
	// Take the widest, so the point sits in the largest lobe rather than a sliver.
	bestLo, bestHi, bestWidth := xs[0], xs[1], xs[1]-xs[0]
	for i := 0; i+1 < len(xs); i += 2 {
		if w := xs[i+1] - xs[i]; w > bestWidth {
			bestLo, bestHi, bestWidth = xs[i], xs[i+1], w
		}
	}
	return (bestLo + bestHi) / 2, y
}

// positionsBBox returns [minLon, minLat, maxLon, maxLat].
func positionsBBox(p [][2]float64) [4]float64 {
	b := [4]float64{p[0][0], p[0][1], p[0][0], p[0][1]}
	for _, c := range p {
		if c[0] < b[0] {
			b[0] = c[0]
		}
		if c[1] < b[1] {
			b[1] = c[1]
		}
		if c[0] > b[2] {
			b[2] = c[0]
		}
		if c[1] > b[3] {
			b[3] = c[1]
		}
	}
	return b
}

// ---------------------------------------------------------------------------
// Per-country resolution budget, per-run cache.
//
// ⚠️ Deliberately per-run state, not a package global: a shared cache would leak
// results between scheduled runs, and a shared budget would let one run starve
// the next.

const (
	// maxGDACSRequestsPerCountry bounds ACTUAL OUTBOUND HTTP REQUESTS for one
	// country's GDACS work in a run (feature-continental-coverage task 5.5).
	//
	// ⚠️ It previously counted *resolutions*, which was misleading by more than an
	// order of magnitude: one resolution issues one event request plus up to
	// maxGDACSEpisodes geometry requests, so a nominal cap of 40 permitted ~840
	// requests. The limit decrements where the request is actually made.
	//
	// ⚠️ Until task 5.5 this was ONE allowance for the whole run, shared by NG
	// and GH. At 46 countries a run-wide allowance would leave the countries late
	// in the run with no lookups at all, so each country now gets a fresh one.
	// 60 is the old run-wide value: one event with 34 episodes (GDACS flood
	// 1104053) costs 35 requests, so 60 still covers the largest event seen
	// plus a few ordinary ones in one country. PROVISIONAL until the 24-hour
	// staging measurement (task 5.11, scripts/bench-continental-ingest/).
	maxGDACSRequestsPerCountry = 60

	// gdacsCountryBudgetDuration is a WALL-CLOCK ceiling on one country's GDACS
	// work in a run (task 5.5), set when the country starts.
	//
	// ⚠️ SCOPE HAS BEEN WRONG BEFORE. It began per EONET *response* (double the
	// intended value), then per run (90 s shared by NG and GH, which protected
	// the lock when the lease was never renewed). What bounds what now:
	//   - the lease: countryBudget (4m30s) caps each country's whole work, and
	//     the lease is renewed before every country, so no country outlives it
	//     whatever this deadline is;
	//   - the run: INGEST_RUN_BUDGET (default 50 min) stops starting countries,
	//     so a run ends before the next hourly tick whatever GDACS does;
	//   - this deadline: how much of the run one country's GDACS lookups may
	//     take. At 45 s, a run with GDACS stalled everywhere spends at most
	//     46 x 45 s = 34.5 min on GDACS and still reaches every country inside
	//     the run budget; at the old 90 s it would spend 69 min and the run
	//     budget would leave the last countries for the next tick.
	// PROVISIONAL until the 24-hour staging measurement (task 5.11).
	gdacsCountryBudgetDuration = 45 * time.Second

	// gdacsRequestTimeout is per request. Deliberately shorter than the
	// country's budget so one stalled request cannot consume the whole allowance.
	gdacsRequestTimeout = 10 * time.Second
)

// RunBudget bounds GDACS work: a fresh request allowance and deadline for each
// country (startCountry, called by IngestWithBudget), and one answer cache for
// the whole run, so an event seen through two neighbours' overlapping boxes is
// looked up once.
//
// ⚠️ Exported only so the run loops (the scheduler's run and cmd/ingest, which
// share it) can create exactly one per run and pass it down. It is not safe for
// concurrent use; ingestion is sequential by design.
type RunBudget struct {
	requestsLeft int
	deadline     time.Time
	// spent counts requests issued for the current country, for the run
	// record (gdacs_requests).
	spent int
	cache map[string]gdacsCacheEntry
}

type gdacsCacheEntry struct {
	geom    GDACSGeometry
	failure resolveFailure
}

// NewRunBudget creates the budget for one ingestion run, with the first
// country's allowance already set.
func NewRunBudget() *RunBudget {
	b := &RunBudget{cache: map[string]gdacsCacheEntry{}}
	b.startCountry()
	return b
}

// startCountry gives the next country a fresh request allowance and deadline.
// The cache is kept: it holds answers, never outages, so it is safe to share.
func (b *RunBudget) startCountry() {
	if b == nil {
		return
	}
	b.requestsLeft = maxGDACSRequestsPerCountry
	b.deadline = time.Now().Add(gdacsCountryBudgetDuration)
	b.spent = 0
}

// spentThisCountry is the number of GDACS requests issued for the current
// country.
func (b *RunBudget) spentThisCountry() int {
	if b == nil {
		return 0
	}
	return b.spent
}

// spend reserves one outbound HTTP request, reporting whether it is allowed.
// Called at the point the request is actually issued, so the cap means what its
// name says.
func (b *RunBudget) spend() bool {
	if b == nil {
		return true
	}
	if b.requestsLeft <= 0 || !time.Now().Before(b.deadline) {
		return false
	}
	b.requestsLeft--
	b.spent++
	return true
}

// resolve is the budgeted, cached entry point used by the ingest loop.
//
// The cache is keyed on source URL AND vertex count, because the vertex count is
// what selects the episode — two events sharing a GDACS id but different
// footprints must not share a cached answer.
func (b *RunBudget) resolve(ctx context.Context, sourceURL string, eonet [][2]float64) (GDACSGeometry, bool) {
	geom, failure := b.resolveTyped(ctx, sourceURL, eonet)
	return geom, failure == resolveOK
}

// resolveTyped is resolve with the failure reason kept, so the ingest loop can
// tell an outage from a refusal (fix-gdacs-degraded-run-status).
func (b *RunBudget) resolveTyped(ctx context.Context, sourceURL string, eonet [][2]float64) (GDACSGeometry, resolveFailure) {
	key := fmt.Sprintf("%s#%d", sourceURL, len(eonet))
	if hit, seen := b.cache[key]; seen {
		return hit.geom, hit.failure
	}
	if b.requestsLeft <= 0 || !time.Now().Before(b.deadline) {
		// Budget exhausted, by calls or by wall clock. The event is skipped rather
		// than stored unverified — the safe direction — but it is coverage we did
		// not even try to get, so it counts as upstream, not as a refusal. Not
		// cached: the next country has a fresh budget.
		return GDACSGeometry{}, resolveUpstream
	}
	// Cap this resolution at whatever remains of the country's budget, so the total
	// cannot drift past it however slow upstream is. The REQUEST COUNT is spent
	// inside gdacsGetJSON, where the requests are actually made.
	cctx, cancel := context.WithDeadline(ctx, b.deadline)
	defer cancel()

	geom, failure := resolveGDACSPolygon(cctx, b, sourceURL, eonet)
	if failure != resolveUpstream {
		// Cache answers, never outages. The cache is shared across every
		// country in a run, so a cached upstream failure for an event that
		// appears in two countries' queries would poison the second without a
		// retry, and a single transient 500 would be replayed as a fact
		// (independent review, PR #280, round 5).
		b.cache[key] = gdacsCacheEntry{geom: geom, failure: failure}
	}
	return geom, failure
}

// polygonPositionsFromGeoJSON extracts [lon, lat] pairs from a Polygon GeoJSON
// document. Returns nil for anything that is not a usable polygon.
func polygonPositionsFromGeoJSON(geoJSON string) [][2]float64 {
	var doc struct {
		Type        string      `json:"type"`
		Coordinates interface{} `json:"coordinates"`
	}
	if json.Unmarshal([]byte(geoJSON), &doc) != nil {
		return nil
	}
	if doc.Type != "Polygon" && doc.Type != "MultiPolygon" {
		return nil
	}
	return collectPositions(doc.Coordinates)
}

// envelopesOverlap reports whether two [minLon, minLat, maxLon, maxLat] boxes
// overlap.
//
// ⚠️ This is envelope overlap, NOT polygon intersection, and the difference is
// real: two polygons can have overlapping bounding boxes while never touching.
// It is deliberately the permissive direction — a flood straddling a border
// belongs to the country it reaches, and admitting a near-miss is far cheaper
// than dropping a real event. The precise test happens later, in PostGIS, where
// the enrichment trigger uses ST_Intersects against actual boundaries.
func envelopesOverlap(a, b [4]float64) bool {
	return a[0] <= b[2] && b[0] <= a[2] && a[1] <= b[3] && b[1] <= a[3]
}
