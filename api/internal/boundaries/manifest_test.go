package boundaries

import (
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"testing"
)

// TestEmbeddedManifestIsValid is the offline CI gate for the checked-in
// manifest (task 2.5): Embedded() runs every spec §1 rule.
func TestEmbeddedManifestIsValid(t *testing.T) {
	m, err := Embedded()
	if err != nil {
		t.Fatalf("embedded manifest: %v", err)
	}
	codes := make([]string, 0, len(m.Entries))
	for _, e := range m.Entries {
		codes = append(codes, e.Code)
	}
	if !sort.StringsAreSorted(codes) {
		t.Errorf("entries must be sorted by code (scripts/boundaries writes them that way): %v", codes)
	}
	for _, code := range []string{"NG", "GH"} {
		e, ok := m.Entry(code)
		if !ok {
			t.Errorf("%s missing from the manifest", code)
			continue
		}
		if e.Levels != "adm1" || !e.IsEnabled() || e.PCodeField == "" {
			t.Errorf("%s: levels=%q enabled=%v pcode_field=%q, want adm1, enabled, a P-code field", code, e.Levels, e.IsEnabled(), e.PCodeField)
		}
	}
	if len(m.Checksum()) != 64 {
		t.Errorf("manifest checksum %q is not a SHA-256", m.Checksum())
	}
	// Every HDX entry names its country's own COD-AB dataset and GeoJSON zip
	// (decided 2026-12-10: the link is resolved from these at load time), so a
	// copy-paste slip cannot load one country's file under another's code.
	for _, e := range m.Entries {
		if e.Source != SourceHDXCODAB {
			continue
		}
		iso3, _, _ := strings.Cut(e.Member, "_")
		if e.HDXDataset != "cod-ab-"+iso3 || e.HDXResource != iso3+"_admin_boundaries.geojson.zip" {
			t.Errorf("%s: hdx_dataset %q, hdx_resource %q; want cod-ab-%s and %s_admin_boundaries.geojson.zip (member %s)",
				e.Code, e.HDXDataset, e.HDXResource, iso3, iso3, e.Member)
		}
	}

	// Country outlines (adm0) name events and are never ingested or offered
	// (spec §2 "Deferred countries", §3, §4): they are plain geoBoundaries
	// files, disabled, with no member or name fields.
	for _, e := range m.Entries {
		if e.Levels != "adm0" {
			continue
		}
		if e.IsEnabled() || e.Source != SourceGeoBoundaries || e.Member != "" || e.NameField != "" || e.PCodeField != "" {
			t.Errorf("%s: adm0 entry must be a disabled geoBoundaries plain file with no member or name fields: %+v", e.Code, e)
		}
	}
	// Every country is named states from HDX COD-AB (decided 2026-12-10):
	// the seven deferred to the shapefile tranche (decided 2026-11-25) now
	// publish GeoJSON, and Burundi and DR Congo, whose zips are 150 MB and
	// 333 MB, load now that an archive is streamed to disk (task 4.6). GA and
	// MG moved on 2026-11-29. Only Western Sahara is disabled (spec §2).
	for _, code := range []string{"BW", "DJ", "LS", "MU", "RW", "SC", "TZ", "BI", "CD", "GA", "MG"} {
		if e, ok := m.Entry(code); !ok || e.Levels != "adm1" || !e.IsEnabled() || e.Source != SourceHDXCODAB {
			t.Errorf("%s: want an enabled adm1 entry from HDX COD-AB", code)
		}
	}
	for _, e := range m.Entries {
		if e.Levels != "adm1" || e.Source != SourceHDXCODAB || e.IsEnabled() != (e.Code != "EH") {
			t.Errorf("%s: levels %s, source %s, enabled %v; want adm1 from HDX COD-AB, enabled unless EH", e.Code, e.Levels, e.Source, e.IsEnabled())
		}
	}
}

func validEntry() map[string]any {
	return map[string]any{
		"code": "XA", "name": "Exland", "levels": "adm1", "source": "hdx-cod-ab", "enabled": true,
		"hdx_dataset":   "cod-ab-xaa",
		"hdx_resource":  "xaa_admin_boundaries.geojson.zip",
		"member":        "xaa_admin1.geojson",
		"member_sha256": strings.Repeat("a", 64),
		"vintage":       "2025-10-30",
		"license":       "cc-by-igo",
		"attribution":   "Exland - Subnational Administrative Boundaries. Licence: CC BY-IGO 3.0.",
		"name_field":    "adm1_name",
		"pcode_field":   "adm1_pcode",
		"bbox":          []float64{50, -30, 51, -29},
	}
}

func manifestJSON(t *testing.T, entries ...map[string]any) []byte {
	t.Helper()
	b, err := json.Marshal(map[string]any{"schema_version": 1, "countries": entries})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestParseRejectsInvalidManifests(t *testing.T) {
	with := func(k string, v any) map[string]any {
		e := validEntry()
		if v == nil {
			delete(e, k)
		} else {
			e[k] = v
		}
		return e
	}
	outline := func(vintage string) map[string]any {
		return map[string]any{
			"code": "XA", "name": "Exland", "levels": "adm0", "source": "geoboundaries", "enabled": false,
			"archive_url": "https://example.org/xa.geojson", "member_sha256": strings.Repeat("a", 64),
			"vintage": vintage, "bbox": []float64{50, -30, 51, -29},
			"license": "public-domain", "attribution": "geoBoundaries (Runfola et al. 2020).",
		}
	}
	if _, err := Parse(manifestJSON(t, outline("2015"))); err != nil {
		t.Errorf("a geoboundaries outline with a year vintage was refused: %v", err)
	}
	tests := []struct {
		name    string
		entries []map[string]any
		want    string
	}{
		{"duplicate code", []map[string]any{validEntry(), validEntry()}, "duplicate code"},
		{"lower-case code", []map[string]any{with("code", "xa")}, "alpha-2"},
		{"alpha-3 code", []map[string]any{with("code", "XAA")}, "alpha-2"},
		{"outline without archive_url", []map[string]any{func() map[string]any { e := outline("2015"); delete(e, "archive_url"); return e }()}, "archive_url is required"},
		{"outline with http archive_url", []map[string]any{func() map[string]any {
			e := outline("2015")
			e["archive_url"] = "http://example.org/a.geojson"
			return e
		}()}, "https"},
		{"outline naming an HDX dataset", []map[string]any{func() map[string]any { e := outline("2015"); e["hdx_dataset"] = "cod-ab-xaa"; return e }()}, "hdx-cod-ab entries only"},
		{"HDX entry with a pinned link", []map[string]any{with("archive_url", "https://example.org/a.zip")}, "not archive_url"},
		{"HDX entry without hdx_dataset", []map[string]any{with("hdx_dataset", nil)}, "hdx_dataset must be"},
		{"HDX dataset given as a URL", []map[string]any{with("hdx_dataset", "https://data.humdata.org/dataset/cod-ab-xaa")}, "hdx_dataset must be"},
		{"upper-case HDX dataset", []map[string]any{with("hdx_dataset", "COD-AB-XAA")}, "hdx_dataset must be"},
		{"HDX entry without hdx_resource", []map[string]any{with("hdx_resource", nil)}, "hdx_resource must be"},
		{"blank hdx_resource", []map[string]any{with("hdx_resource", "  ")}, "hdx_resource must be"},
		{"hdx_resource with a path", []map[string]any{with("hdx_resource", "download/xaa.zip")}, "hdx_resource must be"},
		{"hdx_resource padded", []map[string]any{with("hdx_resource", " xaa.zip")}, "hdx_resource must be"},
		{"no member_sha256", []map[string]any{with("member_sha256", nil)}, "member_sha256"},
		{"short member_sha256", []map[string]any{with("member_sha256", "abc")}, "member_sha256"},
		{"no vintage", []map[string]any{with("vintage", nil)}, "vintage is required"},
		{"bad vintage", []map[string]any{with("vintage", "2025-10")}, "YYYY-MM-DD"},
		{"year vintage on an HDX entry", []map[string]any{with("vintage", "2025")}, "YYYY-MM-DD"},
		{"full-date vintage on a geoboundaries outline", []map[string]any{outline("2015-12-31")}, "must be a year"},
		{"no bbox", []map[string]any{with("bbox", nil)}, "bbox"},
		{"no license", []map[string]any{with("license", nil)}, "license is required"},
		{"unknown license", []map[string]any{with("license", "cc-by-nc-4.0")}, "not a known licence id"},
		{"no attribution", []map[string]any{with("attribution", nil)}, "attribution is required"},
		{"blank attribution", []map[string]any{with("attribution", "  ")}, "attribution is required"},
		{"three-number bbox", []map[string]any{with("bbox", []float64{1, 2, 3})}, "bbox"},
		{"inverted bbox", []map[string]any{with("bbox", []float64{51, -30, 50, -29})}, "min must be below max"},
		{"bbox outside Africa", []map[string]any{with("bbox", []float64{100, 0, 101, 1})}, "Africa rectangle"},
		{"adm1 without member", []map[string]any{with("member", nil)}, "needs member"},
		{"adm1 without name_field", []map[string]any{with("name_field", nil)}, "needs name_field"},
		{"_em member", []map[string]any{with("member", "xaa_admin1_em.geojson")}, "_em variant"},
		{"adm1 from geoboundaries", []map[string]any{with("source", "geoboundaries")}, "must have source"},
		{"unknown levels", []map[string]any{with("levels", "adm2")}, "levels must be"},
		{"no enabled", []map[string]any{with("enabled", nil)}, "enabled is required"},
		{"empty override", []map[string]any{with("name_overrides", map[string]string{"A": ""})}, "name_overrides"},
		{"unknown field", []map[string]any{with("bbx", []float64{1, 2, 3, 4})}, "unknown field"},
		{"no countries", nil, "no countries"},
	}
	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			_, err := Parse(manifestJSON(t, tt.entries...))
			if err == nil {
				t.Fatalf("Parse accepted an invalid manifest")
			}
			if !errors.Is(err, ErrInvalidManifest) {
				t.Errorf("error does not wrap ErrInvalidManifest: %v", err)
			}
			if !strings.Contains(err.Error(), tt.want) {
				t.Errorf("error %q does not mention %q", err, tt.want)
			}
		})
	}
}

func TestParseAcceptsADM0OutlineEntry(t *testing.T) {
	e := validEntry()
	e["levels"], e["source"], e["vintage"] = "adm0", "geoboundaries", "2015"
	e["archive_url"] = "https://example.org/xa.geojson"
	delete(e, "hdx_dataset")
	delete(e, "hdx_resource")
	delete(e, "member")
	delete(e, "name_field")
	delete(e, "pcode_field")
	if _, err := Parse(manifestJSON(t, e)); err != nil {
		t.Fatalf("adm0 outline entry rejected: %v", err)
	}
}

func TestEntryHash(t *testing.T) {
	hashOf := func(t *testing.T, raw string) string {
		t.Helper()
		m, err := Parse([]byte(`{"schema_version":1,"countries":[` + raw + `]}`))
		if err != nil {
			t.Fatal(err)
		}
		return m.Entries[0].Hash()
	}
	base := `{"code":"XA","name":"Exland","levels":"adm1","source":"hdx-cod-ab","enabled":true,` +
		`"hdx_dataset":"cod-ab-xaa","hdx_resource":"a.zip","member":"a_admin1.geojson","member_sha256":"` + strings.Repeat("a", 64) + `",` +
		`"vintage":"2025-10-30","license":"cc-by-igo","attribution":"Exland.","name_field":"adm1_name","name_overrides":{"B":"Bb","A":"Aa"},"bbox":[50,-30,51,-29]}`
	reordered := `{"bbox":[50,-30,51,-29],"name_overrides":{"A":"Aa","B":"Bb"},"name_field":"adm1_name","vintage":"2025-10-30",` +
		`"member_sha256":"` + strings.Repeat("a", 64) + `","member":"a_admin1.geojson","hdx_resource":"a.zip","hdx_dataset":"cod-ab-xaa",` +
		`"attribution":"Exland.","license":"cc-by-igo","enabled":true,"source":"hdx-cod-ab","levels":"adm1","name":"Exland","code":"XA"}`

	h := hashOf(t, base)
	if len(h) != 64 {
		t.Fatalf("hash %q", h)
	}
	if got := hashOf(t, reordered); got != h {
		t.Errorf("key order changed the hash: %s vs %s", got, h)
	}
	if got := hashOf(t, strings.Replace(base, `"enabled":true`, `"enabled":false`, 1)); got != h {
		t.Errorf("enabled changed the hash; it must not (it changes nothing stored)")
	}
	for name, changed := range map[string]string{
		"override":    strings.Replace(base, `"A":"Aa"`, `"A":"Ab"`, 1),
		"bbox":        strings.Replace(base, `[50,-30,51,-29]`, `[50,-30,51.1,-29]`, 1),
		"field":       strings.Replace(base, `"adm1_name"`, `"ADM1_EN"`, 1),
		"name":        strings.Replace(base, `"Exland"`, `"Exlandia"`, 1),
		"attribution": strings.Replace(base, `"Exland."`, `"Exland, revised."`, 1),
		"dataset":     strings.Replace(base, `"cod-ab-xaa"`, `"cod-ab-xab"`, 1),
		"resource":    strings.Replace(base, `"a.zip"`, `"b.zip"`, 1),
	} {
		if got := hashOf(t, changed); got == h {
			t.Errorf("changing the %s did not change the hash", name)
		}
	}
}

func TestManifestChecksumIgnoresWhitespace(t *testing.T) {
	compact := manifestJSON(t, validEntry())
	var pretty strings.Builder
	pretty.WriteString("{\r\n  \"schema_version\": 1,\r\n  \"countries\": [\r\n    ")
	b, err := json.Marshal(validEntry())
	if err != nil {
		t.Fatal(err)
	}
	pretty.Write(b)
	pretty.WriteString("\r\n  ]\r\n}\r\n")

	a, err := Parse(compact)
	if err != nil {
		t.Fatal(err)
	}
	c, err := Parse([]byte(pretty.String()))
	if err != nil {
		t.Fatal(err)
	}
	if a.Checksum() != c.Checksum() {
		t.Errorf("CRLF/whitespace changed the manifest checksum")
	}
}
