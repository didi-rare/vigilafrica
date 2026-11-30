package boundaries

import (
	"encoding/csv"
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"
)

// surveyCSV is the committed survey (task 2.1) the manifest was written from.
const surveyCSV = "../../../scripts/boundaries/survey.csv"

// hdxAttributionRe is the notice scripts/boundaries/boundary_manifest.py
// (hdx_credit) writes for an HDX COD-AB entry: the dataset, its national
// source, OCHA as publisher on HDX, and the licence.
var hdxAttributionRe = regexp.MustCompile(
	`^.+\. Source: (.+)\. Published by (OCHA[^.]*) on the Humanitarian Data Exchange \(data\.humdata\.org\)\. Licence: CC BY-IGO 3\.0\.$`)

const geoBoundariesCitation = "Runfola, D. et al. (2020). geoBoundaries: A global database of political " +
	"administrative boundaries. PLoS ONE 15(4): e0231866"

const osmNotice = "© OpenStreetMap contributors"

// geoBoundariesLicenceID maps geoBoundaries' boundaryLicense text, as the
// survey records it, to a manifest licence id; the same rules as
// boundary_manifest.py geoboundaries_license_id. "" when no rule matches.
func geoBoundariesLicenceID(text string) string {
	t := strings.ToLower(strings.TrimSpace(text))
	switch {
	case t == "public domain":
		return "public-domain"
	case strings.Contains(t, "open database license") && strings.Contains(t, "1.0"):
		return "odbl-1.0"
	case strings.Contains(t, "attribution-sharealike 3.0"):
		return "cc-by-sa-3.0"
	case strings.Contains(t, "attribution 4.0"):
		return "cc-by-4.0"
	}
	return ""
}

type surveyRow struct {
	hdxLicence, gbLicence, gbSource, attribution string
}

func readSurvey(t *testing.T) map[string]surveyRow {
	t.Helper()
	f, err := os.Open(surveyCSV)
	if err != nil {
		t.Fatalf("open survey: %v", err)
	}
	defer f.Close()
	rows, err := csv.NewReader(f).ReadAll()
	if err != nil {
		t.Fatalf("read survey: %v", err)
	}
	col := map[string]int{}
	for i, h := range rows[0] {
		col[h] = i
	}
	for _, h := range []string{"code", "hdx_license", "geoboundaries_license", "geoboundaries_source", "attribution"} {
		if _, ok := col[h]; !ok {
			t.Fatalf("survey has no %s column", h)
		}
	}
	out := map[string]surveyRow{}
	for _, r := range rows[1:] {
		out[r[col["code"]]] = surveyRow{
			hdxLicence: r[col["hdx_license"]], gbLicence: r[col["geoboundaries_license"]],
			gbSource: r[col["geoboundaries_source"]], attribution: r[col["attribution"]],
		}
	}
	return out
}

// licenceProblems checks each entry's licence and attribution against its
// source's terms and the survey that recorded them (decided 2026-11-29:
// attribute everything, proposal P9).
func licenceProblems(entries []Entry, survey map[string]surveyRow) []string {
	var out []string
	add := func(code, format string, args ...any) {
		out = append(out, code+": "+fmt.Sprintf(format, args...))
	}
	for _, e := range entries {
		row, ok := survey[e.Code]
		if !ok {
			add(e.Code, "not in the survey")
			continue
		}
		if e.Attribution != row.attribution {
			add(e.Code, "attribution differs from the survey's")
		}
		switch e.Source {
		case SourceHDXCODAB:
			if e.License != "cc-by-igo" {
				add(e.Code, "an HDX COD-AB entry is CC BY-IGO, not %q", e.License)
			}
			if !strings.Contains(row.hdxLicence, "(cc-by-igo)") {
				add(e.Code, "the survey's HDX licence %q is not cc-by-igo", row.hdxLicence)
			}
			m := hdxAttributionRe.FindStringSubmatch(e.Attribution)
			if m == nil || strings.TrimSpace(m[1]) == "" {
				add(e.Code, "attribution must name the national source and OCHA on HDX: %q", e.Attribution)
			}
		case SourceGeoBoundaries:
			want := geoBoundariesLicenceID(row.gbLicence)
			if want == "" || e.License != want {
				add(e.Code, "licence %q, but the survey records geoBoundaries licence %q (%q)", e.License, row.gbLicence, want)
			}
			if !strings.Contains(e.Attribution, geoBoundariesCitation) {
				add(e.Code, "attribution lacks the geoBoundaries citation")
			}
			if row.gbSource == "" || !strings.Contains(e.Attribution, "Source: "+row.gbSource+".") {
				add(e.Code, "attribution does not name the survey's source %q", row.gbSource)
			}
		default:
			add(e.Code, "unknown source %q", e.Source)
		}
		if e.License == "odbl-1.0" && !strings.Contains(e.Attribution, osmNotice) {
			add(e.Code, "an ODbL entry's attribution must contain %q", osmNotice)
		}
	}
	return out
}

// TestEmbeddedManifestLicencesMatchSources: every licence in the checked-in
// manifest is the source's own (HDX COD-AB is CC BY-IGO; a geoBoundaries
// outline carries the licence the survey recorded for it) and every
// attribution credits what that licence asks for.
func TestEmbeddedManifestLicencesMatchSources(t *testing.T) {
	m, err := Embedded()
	if err != nil {
		t.Fatalf("embedded manifest: %v", err)
	}
	for _, p := range licenceProblems(m.Entries, readSurvey(t)) {
		t.Error(p)
	}
}

// TestLicenceCheckCatchesMislabelledEntries proves each assertion above can
// fail: one mislabelled copy of a real entry per rule.
func TestLicenceCheckCatchesMislabelledEntries(t *testing.T) {
	m, err := Embedded()
	if err != nil {
		t.Fatalf("embedded manifest: %v", err)
	}
	survey := readSurvey(t)
	get := func(code string) Entry {
		e, ok := m.Entry(code)
		if !ok {
			t.Fatalf("%s missing", code)
		}
		return e
	}
	cases := []struct {
		name   string
		mutate func() Entry
		want   string
	}{
		{"HDX entry not CC BY-IGO", func() Entry { e := get("NG"); e.License = "cc-by-4.0"; return e }, "is CC BY-IGO"},
		{"HDX attribution without its national source", func() Entry {
			e := get("NG")
			e.Attribution = "Nigeria - Subnational Administrative Boundaries. Published by OCHA Field Information Services Section (FISS) on the Humanitarian Data Exchange (data.humdata.org). Licence: CC BY-IGO 3.0."
			return e
		}, "must name the national source"},
		{"ODbL outline labelled CC BY 4.0", func() Entry { e := get("LS"); e.License = "cc-by-4.0"; return e }, "survey records geoBoundaries licence"},
		{"public-domain outline labelled ODbL", func() Entry { e := get("BW"); e.License = "odbl-1.0"; return e }, "survey records geoBoundaries licence"},
		{"ODbL attribution without the OSM notice", func() Entry {
			e := get("MU")
			e.Attribution = strings.Replace(e.Attribution, " "+osmNotice+" (https://www.openstreetmap.org/copyright).", "", 1)
			return e
		}, "must contain"},
		{"outline attribution naming another source", func() Entry {
			e := get("SC")
			e.Attribution = strings.Replace(e.Attribution, "Simple Maps", "Natural Earth", 1)
			return e
		}, "does not name the survey's source"},
	}
	for _, c := range cases {
		probs := licenceProblems([]Entry{c.mutate()}, survey)
		found := false
		for _, p := range probs {
			if strings.Contains(p, c.want) {
				found = true
			}
		}
		if !found {
			t.Errorf("%s: problems %q, want one containing %q", c.name, probs, c.want)
		}
	}
}
