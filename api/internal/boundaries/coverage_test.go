package boundaries

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"vigilafrica/api/internal/models"
)

type fakeADM1 struct {
	codes []string
	err   error
}

func (f fakeADM1) ListADM1CountryCodes(context.Context) ([]string, error) { return f.codes, f.err }

// Spec §3 (task 5.1): ingested = enabled `adm1` entries whose ADM1 rows are
// loaded. NotIngested is the enabled `adm1` entries left out.
func TestIngestedFollowsManifestAndLoadedBoundaries(t *testing.T) {
	member := twoStates(t)
	disabled := entryFor("XC", "https://e.org/c.zip", member)
	disabled["enabled"] = false
	m := parseManifest(t,
		entryFor("XA", "https://e.org/a.zip", member),
		entryFor("XB", "https://e.org/b.zip", member),
		disabled,
	)

	// XA loaded, XB never loaded, XC loaded but disabled.
	loaded := map[string]bool{"XA": true, "XC": true}
	var got []string
	for _, e := range m.Ingested(loaded) {
		got = append(got, e.Code)
	}
	if fmt.Sprint(got) != "[XA]" {
		t.Errorf("ingested = %v, want [XA]", got)
	}
	if ni := m.NotIngested(loaded); fmt.Sprint(ni) != "[XB]" {
		t.Errorf("not ingested = %v, want [XB] (a disabled country is not listed)", ni)
	}
	if ni := m.NotIngested(map[string]bool{"XA": true, "XB": true}); ni == nil || len(ni) != 0 {
		t.Errorf("not ingested with every enabled country loaded = %#v, want [] (not null)", ni)
	}

	codes, err := NewCoverage(m, fakeADM1{codes: []string{"XB", "XZ"}}).IngestedCodes(context.Background())
	if err != nil || fmt.Sprint(codes) != "[XB]" {
		t.Errorf("IngestedCodes = %v, %v; want [XB] (XZ is not in the manifest)", codes, err)
	}
	if _, err := NewCoverage(m, fakeADM1{err: errors.New("db down")}).IngestedCodes(context.Background()); err == nil {
		t.Error("an unreadable admin_boundaries must be an error")
	}
}

// In the embedded manifest: the 8 outlines and Western Sahara are never
// ingested, whatever is loaded.
func TestEmbeddedManifestIngestsTheEnabledADM1Countries(t *testing.T) {
	m, err := Embedded()
	if err != nil {
		t.Fatal(err)
	}
	all := map[string]bool{}
	for _, e := range m.Entries {
		all[e.Code] = true
	}
	ingested := m.Ingested(all)
	if len(ingested) != 46 {
		t.Errorf("with every country loaded %d are ingested, want 46", len(ingested))
	}
	for _, e := range ingested {
		if e.Code == "EH" || e.Levels != "adm1" {
			t.Errorf("%s (%s) is ingested", e.Code, e.Levels)
		}
	}
}

type fakeStatusStore struct {
	*fakeStore
	fakeADM1
}

// The /health `boundaries.not_ingested` field: an enabled country with no
// loaded boundaries is listed, so it is visible that it is not ingested.
func TestStatusReporterListsCountriesNotIngested(t *testing.T) {
	member := twoStates(t)
	m := parseManifest(t, entryFor("XA", "https://e.org/a.zip", member), entryFor("XB", "https://e.org/b.zip", member))
	store := fakeStatusStore{fakeStore: newFakeStore(), fakeADM1: fakeADM1{codes: []string{"XA"}}}
	xb, _ := m.Entry("XB")
	h := xb.Hash()
	msg := "download boundary archive: HTTP 503"
	store.sources["XB"] = models.BoundarySource{CountryCode: "XB", FailedEntrySHA256: &h, LastError: &msg}

	st, err := NewStatusReporter(m, store).BoundaryStatus(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(st.NotIngested) != "[XB]" || fmt.Sprint(st.Failed) != "[XB]" {
		t.Errorf("status = %+v, want XB failed and not ingested", st)
	}

	store.fakeADM1 = fakeADM1{err: errors.New("db down")}
	if _, err := NewStatusReporter(m, store).BoundaryStatus(context.Background()); err == nil {
		t.Error("an unreadable admin_boundaries must make the status unreadable (null), not empty")
	}
}
