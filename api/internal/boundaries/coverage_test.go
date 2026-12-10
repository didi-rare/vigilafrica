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
	disabled := hdxEntry("XC", member)
	disabled["enabled"] = false
	// An enabled outline: the manifest schema allows it (only the embedded
	// manifest's test refuses one), and it must still not be ingested, even
	// with ADM1 rows listed for its code.
	outline := hdxEntry("XD", member)
	outline["levels"] = "adm0"
	delete(outline, "name_field")
	delete(outline, "pcode_field")
	m := parseManifest(t,
		hdxEntry("XA", member),
		hdxEntry("XB", member),
		disabled,
		outline,
	)

	// XA loaded, XB never loaded, XC loaded but disabled, XD an outline.
	loaded := map[string]bool{"XA": true, "XC": true, "XD": true}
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

// In the embedded manifest: Western Sahara, disabled, is never ingested,
// whatever is loaded; the other 54 are.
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
	if len(ingested) != 54 {
		t.Errorf("with every country loaded %d are ingested, want 54", len(ingested))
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
	m := parseManifest(t, hdxEntry("XA", member), hdxEntry("XB", member))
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
