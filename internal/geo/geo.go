// Package geo answers "which areas is this point in?" from public boundary
// layers (council districts, neighborhoods, Metro districts, ...).
//
// The boundaries are downloaded once by `civic boundaries` into a single
// JSON file in the data directory. Lookups then run entirely in this process:
// a visitor's location is never sent to a third party, never stored and
// never logged.
package geo

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"time"
)

// Point is a WGS 84 longitude/latitude pair.
type Point struct{ Lon, Lat float64 }

// Valid reports whether p is a real coordinate.
func (p Point) Valid() bool {
	return !math.IsNaN(p.Lat) && !math.IsNaN(p.Lon) && p.Lat >= -90 && p.Lat <= 90 && p.Lon >= -180 && p.Lon <= 180
}

// ring is a closed list of points; the last point may or may not repeat the first.
type ring [][2]float64

// polygon is an outer ring followed by holes.
type polygon []ring

type bbox struct{ minX, minY, maxX, maxY float64 }

func (b bbox) contains(p Point) bool {
	return p.Lon >= b.minX && p.Lon <= b.maxX && p.Lat >= b.minY && p.Lat <= b.maxY
}

// File is what `civic boundaries` writes.
type File struct {
	FetchedAt time.Time   `json:"fetched_at"`
	Layers    []LayerData `json:"layers"`
}

// LayerData is one downloaded layer.
type LayerData struct {
	ID          string        `json:"id"`
	Label       string        `json:"label"`
	Source      string        `json:"source"`
	Attribution string        `json:"attribution"`
	Features    []FeatureData `json:"features"`
}

// FeatureData is one area: its name, a few extra public attributes, and its
// GeoJSON geometry (Polygon or MultiPolygon, WGS 84).
type FeatureData struct {
	Name     string            `json:"name"`
	Extra    map[string]string `json:"extra,omitempty"`
	Geometry json.RawMessage   `json:"geometry"`
}

// Area is one match for a point.
type Area struct {
	Layer string            `json:"layer"`
	Label string            `json:"label"`
	Name  string            `json:"name"`
	Extra map[string]string `json:"extra,omitempty"`
}

// LayerInfo describes a loaded layer.
type LayerInfo struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	Source      string `json:"source"`
	Attribution string `json:"attribution"`
	Areas       int    `json:"areas"`
}

type feature struct {
	area  Area
	box   bbox
	polys []polygon
}

// Index finds the areas containing a point.
type Index struct {
	FetchedAt time.Time
	Layers    []LayerInfo
	features  []feature // in layer order
}

// Load reads a boundaries file. A missing file returns an error wrapping
// os.ErrNotExist.
func Load(path string) (*Index, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var f File
	if err := json.Unmarshal(b, &f); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return NewIndex(&f)
}

// NewIndex builds an index from a boundaries file's contents.
func NewIndex(f *File) (*Index, error) {
	ix := &Index{FetchedAt: f.FetchedAt}
	for _, l := range f.Layers {
		info := LayerInfo{ID: l.ID, Label: l.Label, Source: l.Source, Attribution: l.Attribution}
		for _, fd := range l.Features {
			polys, err := parseGeometry(fd.Geometry)
			if err != nil {
				return nil, fmt.Errorf("layer %s, %q: %w", l.ID, fd.Name, err)
			}
			if len(polys) == 0 {
				continue
			}
			ix.features = append(ix.features, feature{
				area:  Area{Layer: l.ID, Label: l.Label, Name: fd.Name, Extra: fd.Extra},
				box:   boundsOf(polys),
				polys: polys,
			})
			info.Areas++
		}
		ix.Layers = append(ix.Layers, info)
	}
	return ix, nil
}

// Lookup returns every area containing p, in layer order. A point can be in
// more than one area of a layer where areas overlap (Portland has shared
// neighborhood areas).
func (ix *Index) Lookup(p Point) []Area {
	out := []Area{}
	for i := range ix.features {
		f := &ix.features[i]
		if !f.box.contains(p) {
			continue
		}
		for _, poly := range f.polys {
			if poly.contains(p) {
				out = append(out, f.area)
				break
			}
		}
	}
	return out
}

func (pg polygon) contains(p Point) bool {
	if len(pg) == 0 || !pg[0].contains(p) {
		return false
	}
	for _, hole := range pg[1:] {
		if hole.contains(p) {
			return false
		}
	}
	return true
}

// contains is the even-odd ray casting test.
func (r ring) contains(p Point) bool {
	in := false
	n := len(r)
	for i, j := 0, n-1; i < n; j, i = i, i+1 {
		xi, yi := r[i][0], r[i][1]
		xj, yj := r[j][0], r[j][1]
		if (yi > p.Lat) != (yj > p.Lat) && p.Lon < (xj-xi)*(p.Lat-yi)/(yj-yi)+xi {
			in = !in
		}
	}
	return in
}

func boundsOf(polys []polygon) bbox {
	b := bbox{math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)}
	for _, pg := range polys {
		if len(pg) == 0 {
			continue
		}
		for _, c := range pg[0] {
			b.minX, b.maxX = math.Min(b.minX, c[0]), math.Max(b.maxX, c[0])
			b.minY, b.maxY = math.Min(b.minY, c[1]), math.Max(b.maxY, c[1])
		}
	}
	return b
}

type geometry struct {
	Type        string          `json:"type"`
	Coordinates json.RawMessage `json:"coordinates"`
}

func parseGeometry(raw json.RawMessage) ([]polygon, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	var g geometry
	if err := json.Unmarshal(raw, &g); err != nil {
		return nil, err
	}
	switch g.Type {
	case "Polygon":
		var pg polygon
		if err := json.Unmarshal(g.Coordinates, &pg); err != nil {
			return nil, err
		}
		return []polygon{pg}, nil
	case "MultiPolygon":
		var mp []polygon
		if err := json.Unmarshal(g.Coordinates, &mp); err != nil {
			return nil, err
		}
		return mp, nil
	}
	return nil, errors.New("unsupported geometry type " + g.Type)
}

// FileName is the boundaries file's name inside the data directory.
const FileName = "boundaries.json"

// Save writes f to path atomically, so a server reading it never sees half a file.
func Save(path string, f *File) error {
	b, err := json.Marshal(f)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".boundaries-*.json")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmp.Name(), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
