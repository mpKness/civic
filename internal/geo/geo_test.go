package geo

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// square returns a GeoJSON Polygon from (x0,y0) to (x1,y1), optionally with a hole.
func square(x0, y0, x1, y1 float64, hole ...float64) json.RawMessage {
	r := func(a, b, c, d float64) string {
		return fmt.Sprintf("[[%g,%g],[%g,%g],[%g,%g],[%g,%g],[%g,%g]]", a, b, c, b, c, d, a, d, a, b)
	}
	rings := r(x0, y0, x1, y1)
	if len(hole) == 4 {
		rings += "," + r(hole[0], hole[1], hole[2], hole[3])
	}
	return json.RawMessage(`{"type":"Polygon","coordinates":[` + rings + `]}`)
}

func testFile() *File {
	return &File{FetchedAt: time.Date(2026, 12, 17, 0, 0, 0, 0, time.UTC), Layers: []LayerData{
		{ID: "council_district", Label: "District", Features: []FeatureData{
			{Name: "1", Geometry: square(-122.6, 45.4, -122.5, 45.6)},
			// District 2 has a hole and a second island.
			{Name: "2", Geometry: json.RawMessage(`{"type":"MultiPolygon","coordinates":[
				[[[-122.7,45.4],[-122.6,45.4],[-122.6,45.6],[-122.7,45.6],[-122.7,45.4]],
				 [[-122.65,45.45],[-122.62,45.45],[-122.62,45.48],[-122.65,45.48],[-122.65,45.45]]],
				[[[-123,45],[-122.9,45],[-122.9,45.1],[-123,45.1],[-123,45]]]]}`)},
		}},
		{ID: "neighborhood", Label: "Neighborhood", Features: []FeatureData{
			{Name: "Overlap A", Geometry: square(-122.56, 45.5, -122.52, 45.55)},
			{Name: "Overlap B", Geometry: square(-122.54, 45.5, -122.50, 45.55), Extra: map[string]string{"jurisdiction": "Portland"}},
			{Name: "Empty", Geometry: json.RawMessage(`null`)},
		}},
	}}
}

func names(as []Area) string {
	var s []string
	for _, a := range as {
		s = append(s, a.Layer+":"+a.Name)
	}
	return strings.Join(s, ",")
}

func TestLookup(t *testing.T) {
	f := testFile()
	ix, err := NewIndex(f)
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		p    Point
		want string
	}{
		{Point{-122.58, 45.45}, "council_district:1"},
		{Point{-122.53, 45.52}, "council_district:1,neighborhood:Overlap A,neighborhood:Overlap B"},
		{Point{-122.68, 45.5}, "council_district:2"},
		{Point{-122.63, 45.46}, ""}, // in district 2's hole
		{Point{-122.95, 45.05}, "council_district:2"},
		{Point{-121, 44}, ""},
	}
	for _, c := range cases {
		if got := names(ix.Lookup(c.p)); got != c.want {
			t.Errorf("Lookup(%v) = %q, want %q", c.p, got, c.want)
		}
	}
	if got := ix.Lookup(Point{-121, 44}); got == nil || len(got) != 0 {
		t.Errorf("no match should be an empty slice, got %#v", got)
	}
	if len(ix.Layers) != 2 || ix.Layers[0].Areas != 2 || ix.Layers[1].Areas != 2 {
		t.Errorf("Layers = %+v", ix.Layers)
	}
	b := ix.Lookup(Point{-122.51, 45.52})
	if len(b) != 2 || b[1].Extra["jurisdiction"] != "Portland" || b[1].Label != "Neighborhood" {
		t.Errorf("extra attributes = %+v", b)
	}
}

func TestPointValid(t *testing.T) {
	for p, want := range map[Point]bool{{-122.6, 45.5}: true, {0, 91}: false, {181, 0}: false, {-180, -90}: true} {
		if p.Valid() != want {
			t.Errorf("%v.Valid() = %v", p, !want)
		}
	}
}

func TestSaveLoad(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	if _, err := Load(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing file: %v", err)
	}
	f := testFile()
	f.Layers[0].Features = f.Layers[0].Features[:1]
	if err := Save(path, f); err != nil {
		t.Fatal(err)
	}
	ix, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if !ix.FetchedAt.Equal(f.FetchedAt) || names(ix.Lookup(Point{-122.58, 45.45})) != "council_district:1" {
		t.Errorf("round trip lost data: %+v", ix)
	}
}

func TestBadGeometry(t *testing.T) {
	f := &File{Layers: []LayerData{{ID: "x", Features: []FeatureData{{Name: "a", Geometry: json.RawMessage(`{"type":"Point","coordinates":[1,2]}`)}}}}}
	if _, err := NewIndex(f); err == nil {
		t.Fatal("want an error for a Point")
	}
}

// fakeServer serves n features named by the layer's fields, PageSize at a time.
func fakeServer(t *testing.T, n int, props func(i int) string) (Getter, *[]string) {
	var urls []string
	return func(ctx context.Context, raw string) ([]byte, error) {
		urls = append(urls, raw)
		u, err := url.Parse(raw)
		if err != nil {
			return nil, err
		}
		q := u.Query()
		if q.Get("f") != "geojson" || q.Get("outSR") != "4326" || q.Get("where") != "1=1" || !strings.HasSuffix(u.Path, "/0/query") {
			t.Errorf("unexpected query %s", raw)
		}
		off, _ := strconv.Atoi(q.Get("resultOffset"))
		var feats []string
		for i := off; i < n && i < off+PageSize; i++ {
			feats = append(feats, fmt.Sprintf(`{"type":"Feature","geometry":%s,"properties":%s}`, square(float64(i), 0, float64(i)+1, 1), props(i)))
		}
		more := off+PageSize < n
		return []byte(fmt.Sprintf(`{"type":"FeatureCollection","features":[%s],"properties":{"exceededTransferLimit":%v}}`, strings.Join(feats, ","), more)), nil
	}, &urls
}

func TestDownloadPages(t *testing.T) {
	get, urls := fakeServer(t, PageSize+3, func(i int) string {
		if i == 7 {
			return `{"DISTRICT":null}` // unnamed: skipped
		}
		return fmt.Sprintf(`{"district":"District 0%d","NAME":"Councilor %d","EMAIL":"x@example.com"}`, i%4+1, i)
	})
	l := Layer{ID: "d", Label: "D", URL: "https://example.com/arcgis/rest/services/X/FeatureServer/0/", NameFields: []string{"DISTRICT"}, Number: true,
		Extra: map[string][]string{"councilor": {"name"}}}
	f, err := Download(context.Background(), get, []Layer{l}, time.Unix(0, 0))
	if err != nil {
		t.Fatal(err)
	}
	if len(*urls) != 2 {
		t.Errorf("requests = %d, want 2", len(*urls))
	}
	ld := f.Layers[0]
	if len(ld.Features) != PageSize+2 {
		t.Fatalf("features = %d", len(ld.Features))
	}
	if ft := ld.Features[0]; ft.Name != "1" || ft.Extra["councilor"] != "Councilor 0" || len(ft.Extra) != 1 {
		t.Errorf("first feature = %+v", ft)
	}
	if ld.Source != l.URL || ld.Label != "D" {
		t.Errorf("layer = %+v", ld)
	}
}

func TestDownloadNumbersAndErrors(t *testing.T) {
	get, _ := fakeServer(t, 2, func(i int) string { return fmt.Sprintf(`{"DISTRICT":%d}`, i+5) })
	ld, err := DownloadLayer(context.Background(), get, Layer{ID: "m", URL: "https://e.com/x/0", NameFields: []string{"DISTRICT"}, Number: true})
	if err != nil || ld.Features[1].Name != "6" {
		t.Fatalf("numeric names: %+v %v", ld, err)
	}
	if _, err := DownloadLayer(context.Background(), get, Layer{ID: "m", URL: "https://e.com/x/0", NameFields: []string{"NOPE"}}); err == nil || !strings.Contains(err.Error(), "name_fields") {
		t.Errorf("no names: %v", err)
	}
	errGet := func(context.Context, string) ([]byte, error) {
		return []byte(`{"error":{"code":400,"message":"Invalid query","details":["bad field"]}}`), nil
	}
	if _, err := DownloadLayer(context.Background(), errGet, Layer{ID: "m", URL: "https://e.com/x/0", NameFields: []string{"A"}}); err == nil || !strings.Contains(err.Error(), "Invalid query") {
		t.Errorf("server error: %v", err)
	}
}

func TestDefaultLayers(t *testing.T) {
	seen := map[string]bool{}
	for _, l := range DefaultLayers {
		if seen[l.ID] || l.Label == "" || l.Attribution == "" || len(l.NameFields) == 0 || !strings.HasPrefix(l.URL, "https://") {
			t.Errorf("bad layer %+v", l)
		}
		seen[l.ID] = true
	}
	if !seen["council_district"] {
		t.Error("the council district layer is what the UI matches councilors on")
	}
}

func TestLoadLayers(t *testing.T) {
	dir := t.TempDir()
	good := filepath.Join(dir, "good.json")
	os.WriteFile(good, []byte(`[{"id":"a","label":"A","url":"https://e.com/x/0","name_fields":["N"]}]`), 0o644)
	ls, err := LoadLayers(good)
	if err != nil || len(ls) != 1 || ls[0].NameFields[0] != "N" {
		t.Errorf("LoadLayers = %+v, %v", ls, err)
	}
	bad := filepath.Join(dir, "bad.json")
	os.WriteFile(bad, []byte(`[{"id":"a"}]`), 0o644)
	if _, err := LoadLayers(bad); err == nil {
		t.Error("want an error for a layer without url")
	}
}
