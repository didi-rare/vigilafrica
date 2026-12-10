package boundaries

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"regexp"
	"sort"
	"strings"

	"vigilafrica/api/internal/models"
)

// wgs84CRSRe accepts the CRS names GeoJSON files use for WGS84 lon/lat. HDX
// writes urn:ogc:def:crs:OGC:1.3:CRS84; a file with no crs member is WGS84 by
// RFC 7946.
var wgs84CRSRe = regexp.MustCompile(`(CRS84|EPSG::?4326)$`)

// geoFeature is one feature of a member, decoded one at a time.
type geoFeature struct {
	Properties map[string]any  `json:"properties"`
	Geometry   json.RawMessage `json:"geometry"`
}

// parseUnits turns a verified member into rows for admin_boundaries: for an
// adm1 entry one unit per feature, named from name_field with name_overrides
// applied and keyed by pcode_field; for an adm0 entry the features' geometries
// (unioned in SQL into one outline).
//
// The FeatureCollection is decoded one feature at a time and ctx is checked
// between features, so a parse that outruns its deadline (ParseTimeout, under
// the scheduler lease) stops instead of running on after the lease.
func parseUnits(ctx context.Context, data []byte, e Entry, log *slog.Logger) ([]models.BoundaryUnit, error) {
	bad := func(err error) error { return fmt.Errorf("%w: %w", ErrBadGeoJSON, err) }
	dec := json.NewDecoder(bytes.NewReader(data))
	if tok, err := dec.Token(); err != nil {
		return nil, bad(err)
	} else if tok != json.Delim('{') {
		return nil, fmt.Errorf("%w: not a JSON object", ErrBadGeoJSON)
	}
	var (
		fcType  string
		crsName string
		units   []models.BoundaryUnit
		count   int
	)
	usedOverride := map[string]bool{}
	for dec.More() {
		keyTok, err := dec.Token()
		if err != nil {
			return nil, bad(err)
		}
		key, _ := keyTok.(string)
		switch key {
		case "type":
			if err := dec.Decode(&fcType); err != nil {
				return nil, bad(err)
			}
		case "crs":
			var crs *struct {
				Properties struct {
					Name string `json:"name"`
				} `json:"properties"`
			}
			if err := dec.Decode(&crs); err != nil {
				return nil, bad(err)
			}
			if crs != nil {
				crsName = crs.Properties.Name
			}
		case "features":
			tok, err := dec.Token()
			if err != nil {
				return nil, bad(err)
			}
			if tok == nil { // "features": null
				continue
			}
			if tok != json.Delim('[') {
				return nil, fmt.Errorf("%w: features is not an array", ErrBadGeoJSON)
			}
			for dec.More() {
				if ctx.Err() != nil {
					return nil, fmt.Errorf("parse boundary member %s: stopped after %d features: %w", e.Member, count, context.Cause(ctx))
				}
				var f geoFeature
				if err := dec.Decode(&f); err != nil {
					return nil, bad(err)
				}
				u, err := unitOf(f, count, e, usedOverride)
				if err != nil {
					return nil, err
				}
				units = append(units, u)
				count++
			}
			if _, err := dec.Token(); err != nil { // ]
				return nil, bad(err)
			}
		default:
			var skip json.RawMessage
			if err := dec.Decode(&skip); err != nil {
				return nil, bad(err)
			}
		}
	}
	if _, err := dec.Token(); err != nil { // }
		return nil, bad(err)
	}
	if fcType != "FeatureCollection" {
		return nil, fmt.Errorf("%w: type %q", ErrBadGeoJSON, fcType)
	}
	if crsName != "" && !wgs84CRSRe.MatchString(crsName) {
		return nil, fmt.Errorf("%w: CRS %q is not WGS84 lon/lat", ErrBadGeoJSON, crsName)
	}
	if len(units) == 0 {
		return nil, ErrNoFeatures
	}
	// The member is pinned by its checksum, so an override that matches no
	// feature is a manifest error (a key mistyped, or left behind by a re-pin
	// whose source fixed or renamed the unit), never a source change. It
	// fails the entry instead of silently naming nothing.
	var unused []string
	for from := range e.NameOverrides {
		if !usedOverride[from] {
			unused = append(unused, from)
		}
	}
	if len(unused) > 0 {
		sort.Strings(unused)
		log.Error("name override matches no feature in the source", "override_from", unused)
		return nil, fmt.Errorf("%w: %q", ErrUnusedOverride, unused)
	}
	return units, nil
}

// unitOf turns feature i into a unit, applying name_overrides (and noting
// which were used) for an adm1 entry.
func unitOf(f geoFeature, i int, e Entry, usedOverride map[string]bool) (models.BoundaryUnit, error) {
	var g struct {
		Type string `json:"type"`
	}
	if len(f.Geometry) == 0 || string(f.Geometry) == "null" {
		return models.BoundaryUnit{}, fmt.Errorf("%w: feature %d has no geometry", ErrBadGeoJSON, i)
	}
	if err := json.Unmarshal(f.Geometry, &g); err != nil {
		return models.BoundaryUnit{}, fmt.Errorf("%w: feature %d geometry: %w", ErrBadGeoJSON, i, err)
	}
	if g.Type != "Polygon" && g.Type != "MultiPolygon" {
		return models.BoundaryUnit{}, fmt.Errorf("%w: feature %d geometry is %q, want Polygon or MultiPolygon", ErrBadGeoJSON, i, g.Type)
	}
	u := models.BoundaryUnit{GeometryJSON: string(f.Geometry)}
	if e.Levels == models.BoundaryLevelsADM1 {
		name, _ := f.Properties[e.NameField].(string)
		name = strings.TrimSpace(name)
		if name == "" {
			return models.BoundaryUnit{}, fmt.Errorf("%w: feature %d has no %q", ErrFeatureWithoutName, i, e.NameField)
		}
		if fixed, ok := e.NameOverrides[name]; ok {
			usedOverride[name] = true
			name = fixed
		}
		u.Name = name
		if e.PCodeField != "" {
			if p, ok := f.Properties[e.PCodeField].(string); ok && strings.TrimSpace(p) != "" {
				p = strings.TrimSpace(p)
				u.PCode = &p
			}
		}
	}
	return u, nil
}
