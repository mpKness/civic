// Package places suggests which areas of the city a document is about.
//
// Adapters record the places a document's page names (addresses, streets,
// neighborhoods, named areas, council districts). From those this package
// suggests document areas:
//
//   - a named neighborhood, named area or council district is suggested as is;
//   - a street address is looked up once (US Census geocoder, cached in the
//     database) and the point is matched against the boundaries downloaded by
//     `civic boundaries`, giving its council district and neighborhood;
//   - "citywide" is suggested for documents that say so.
//
// Streets without a house number and tax lot numbers are shown on the
// document page but not placed. Nothing is linked without a person's
// approval, and rejected suggestions are never made again (see store).
package places

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"unicode"

	"github.com/mpKness/civic/internal/geo"
	"github.com/mpKness/civic/internal/model"
	"github.com/mpKness/civic/internal/store"
)

// Options configure a run.
type Options struct {
	// Boundaries places geocoded addresses; nil skips them.
	Boundaries *geo.Index
	// Geocoder looks up addresses not already cached; nil uses the cache only.
	Geocoder Geocoder
	// City is appended to addresses for lookup, e.g. "Portland, OR".
	City string
	// CityName is the city layer's name for the city, e.g. "Portland":
	// addresses that land outside it are not placed.
	CityName string
	// Neighborhoods are the official spellings; boundary layer names are
	// matched to them ignoring case and punctuation.
	Neighborhoods []string
	Log           *slog.Logger
}

// Result summarizes one run.
type Result struct {
	Addresses   int // addresses named
	Looked      int // looked up this run
	Cached      int // answered from the cache
	Placed      int // addresses that landed in at least one area
	NoMatch     int // addresses the geocoder didn't find (or found outside the city)
	Failed      int // lookups that failed (network); retried next run
	Suggestions int
	Added       int
	Removed     int
	// NoBoundaries is set when addresses could not be placed because
	// `civic boundaries` has not been run.
	NoBoundaries bool
	// Stopped is set when lookups were abandoned after repeated failures.
	Stopped error
}

// Base scores by origin; naming the place in the title adds titleBonus.
var baseScore = map[string]float64{
	"address": 0.8, "district": 0.8, "neighborhood": 0.6, "area": 0.4, "citywide": 0.3,
}

const titleBonus = 0.2

// Suggest recomputes all area suggestions and syncs them to the store.
func Suggest(ctx context.Context, st *store.Store, o Options) (Result, error) {
	var res Result
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	if o.City == "" {
		o.City = "Portland, OR"
	}
	if o.CityName == "" {
		o.CityName = "Portland"
	}
	canon := map[string]string{}
	for _, n := range o.Neighborhoods {
		canon[key(n)] = n
	}
	ps, err := st.AllPlaces(ctx)
	if err != nil {
		return res, err
	}

	type akey struct {
		doc         model.ID
		layer, name string
	}
	best := map[akey]int{}
	var out []store.DocumentArea
	add := func(p store.PlaceInput, layer, name, origin, evidence string) {
		score := baseScore[origin]
		if p.InTitle {
			score += titleBonus
		}
		k := akey{p.DocumentID, layer, name}
		if i, ok := best[k]; ok {
			if score > out[i].Score {
				out[i].Score, out[i].Origin, out[i].Evidence = score, origin, evidence
			}
			return
		}
		best[k] = len(out)
		out = append(out, store.DocumentArea{DocumentID: p.DocumentID, Layer: layer, Name: name, Origin: origin, Evidence: evidence, Score: score})
	}

	gc := o.Geocoder
	failures := 0
	for _, p := range ps {
		switch p.Kind {
		case model.PlaceNeighborhood:
			add(p, "neighborhood", p.Value, "neighborhood", p.Context)
		case model.PlaceDistrict:
			add(p, "council_district", p.Value, "district", p.Context)
		case model.PlaceArea:
			add(p, store.AreaNamed, p.Value, "area", p.Context)
		case model.PlaceCitywide:
			add(p, store.AreaCitywide, "Citywide", "citywide", p.Context)
		case model.PlaceAddress:
			res.Addresses++
			q := p.Value + ", " + o.City
			g, err := st.CachedGeocode(ctx, q)
			if err != nil {
				return res, err
			}
			if g != nil {
				res.Cached++
			} else if gc != nil {
				r, err := gc.Geocode(ctx, q)
				if ctx.Err() != nil {
					return res, ctx.Err()
				}
				if err != nil {
					res.Failed++
					failures++
					o.Log.Warn("address lookup failed", "address", q, "err", err)
					if failures >= 3 {
						res.Stopped = fmt.Errorf("address lookups stopped after %d failures in a row: %w", failures, err)
						gc = nil
					}
					continue
				}
				failures = 0
				res.Looked++
				r.Query, r.Source = q, gc.Name()
				if err := st.SaveGeocode(ctx, r); err != nil {
					return res, err
				}
				g = &r
			}
			if g == nil {
				continue
			}
			if !g.Matched {
				res.NoMatch++
				continue
			}
			if o.Boundaries == nil {
				res.NoBoundaries = true
				continue
			}
			areas := o.Boundaries.Lookup(geo.Point{Lon: g.Lon, Lat: g.Lat})
			if hasLayer(o.Boundaries, "city") && !inCity(areas, o.CityName) {
				res.NoMatch++
				continue
			}
			placed := false
			for _, a := range areas {
				var layer, name string
				switch a.Layer {
				case "council_district":
					layer, name = a.Layer, a.Name
				case "neighborhood":
					if j := a.Extra["jurisdiction"]; j != "" && !strings.EqualFold(j, o.CityName) {
						continue
					}
					n, ok := neighborhoodName(a.Name, canon)
					if !ok {
						continue
					}
					layer, name = a.Layer, n
				default:
					continue
				}
				placed = true
				label := name
				if layer == "council_district" {
					label = "council district " + name
				}
				ev := fmt.Sprintf("%s is in %s.", p.Value, label)
				if g.Address != "" {
					ev = fmt.Sprintf("%s is in %s (found as %s).", p.Value, label, g.Address)
				}
				if p.Context != "" {
					ev += " " + p.Context
				}
				add(p, layer, name, "address", ev)
			}
			if placed {
				res.Placed++
			}
		}
	}
	res.Suggestions = len(out)
	if res.Added, res.Removed, err = st.SyncAreaSuggestions(ctx, out); err != nil {
		return res, err
	}
	return res, nil
}

func hasLayer(ix *geo.Index, id string) bool {
	for _, l := range ix.Layers {
		if l.ID == id && l.Areas > 0 {
			return true
		}
	}
	return false
}

func inCity(areas []geo.Area, city string) bool {
	for _, a := range areas {
		if a.Layer == "city" && strings.EqualFold(strings.TrimSpace(a.Name), city) {
			return true
		}
	}
	return false
}

// neighborhoodName maps a boundary layer's name ("MT. SCOTT-ARLETA") to the
// official spelling ("Mt. Scott-Arleta"). Shared and unclaimed areas are
// skipped; other unknown names are title-cased.
func neighborhoodName(name string, canon map[string]string) (string, bool) {
	if n, ok := canon[key(name)]; ok {
		return n, true
	}
	trimmed := name
	for _, suf := range []string{" NEIGHBORHOOD ASSOCIATION", " NA", " NEIGHBORHOOD"} {
		if strings.HasSuffix(strings.ToUpper(trimmed), suf) {
			trimmed = trimmed[:len(trimmed)-len(suf)]
		}
	}
	if n, ok := canon[key(trimmed)]; ok {
		return n, true
	}
	u := strings.ToUpper(name)
	if strings.Contains(u, "/") || strings.Contains(u, "SHARED") || strings.Contains(u, "UNCLAIMED") || strings.TrimSpace(name) == "" {
		return "", false
	}
	if len(canon) > 0 {
		return "", false // not a Portland neighborhood
	}
	return titleCase(trimmed), true
}

func key(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func titleCase(s string) string {
	words := strings.Fields(strings.ToLower(s))
	for i, w := range words {
		r := []rune(w)
		r[0] = unicode.ToUpper(r[0])
		words[i] = string(r)
	}
	return strings.Join(words, " ")
}
