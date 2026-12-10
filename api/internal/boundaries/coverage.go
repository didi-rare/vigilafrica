package boundaries

import "context"

// ADM1Lister lists the country codes that have ADM1 rows in admin_boundaries.
// Implemented by the database repository (ListADM1CountryCodes).
type ADM1Lister interface {
	ListADM1CountryCodes(ctx context.Context) ([]string, error)
}

// Ingested returns, in manifest order, the entries that are ingested: enabled
// `adm1` entries whose ADM1 rows are loaded (feature-continental-coverage
// spec §3). loadedADM1 holds the codes with ADM1 rows in admin_boundaries.
//
// An enabled country that has never loaded is left out, so its events are not
// fetched before there are boundaries to name them. A country that loaded once
// keeps being ingested on those boundaries while a refresh of its entry fails:
// the rows stay until a load replaces them.
func (m *Manifest) Ingested(loadedADM1 map[string]bool) []Entry {
	var out []Entry
	for _, e := range m.Entries {
		if e.IsEnabled() && e.Levels == "adm1" && loadedADM1[e.Code] {
			out = append(out, e)
		}
	}
	return out
}

// NotIngested returns, in manifest order, the codes of enabled `adm1` entries
// whose ADM1 rows are not loaded: the countries Ingested leaves out. Never nil.
func (m *Manifest) NotIngested(loadedADM1 map[string]bool) []string {
	out := make([]string, 0)
	for _, e := range m.Entries {
		if e.IsEnabled() && e.Levels == "adm1" && !loadedADM1[e.Code] {
			out = append(out, e.Code)
		}
	}
	return out
}

// Coverage answers which countries are ingested now, from the manifest and
// admin_boundaries. It is read at the start of every ingestion run and by
// /ready, so both use the same rule.
type Coverage struct {
	manifest *Manifest
	store    ADM1Lister
}

// NewCoverage builds a Coverage over the manifest and admin_boundaries.
func NewCoverage(m *Manifest, store ADM1Lister) *Coverage {
	return &Coverage{manifest: m, store: store}
}

// IngestedEntries returns the entries ingested now (see Manifest.Ingested).
func (c *Coverage) IngestedEntries(ctx context.Context) ([]Entry, error) {
	codes, err := c.store.ListADM1CountryCodes(ctx)
	if err != nil {
		return nil, err
	}
	return c.manifest.Ingested(codeSet(codes)), nil
}

// IngestedCodes returns the codes of the entries ingested now.
func (c *Coverage) IngestedCodes(ctx context.Context) ([]string, error) {
	entries, err := c.IngestedEntries(ctx)
	if err != nil {
		return nil, err
	}
	codes := make([]string, 0, len(entries))
	for _, e := range entries {
		codes = append(codes, e.Code)
	}
	return codes, nil
}

func codeSet(codes []string) map[string]bool {
	set := make(map[string]bool, len(codes))
	for _, c := range codes {
		set[c] = true
	}
	return set
}
