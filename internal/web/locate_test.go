package web

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mpKness/civic/internal/geo"
)

func TestLocate(t *testing.T) {
	dir := t.TempDir()
	h := New(testStore(t), Options{UI: testUI, DataDir: dir}).Handler()

	// Before `civic boundaries`: the lookup says it's unavailable.
	rec := get(t, h, "GET", "/api/locate")
	if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != `{"available":false}` {
		t.Fatalf("unavailable: %d %s", rec.Code, rec.Body)
	}
	if rec := get(t, h, "GET", "/api/locate?lat=45.5&lon=-122.6"); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("lookup without boundaries: %d", rec.Code)
	}

	square := `{"type":"Polygon","coordinates":[[[-122.7,45.4],[-122.5,45.4],[-122.5,45.6],[-122.7,45.6],[-122.7,45.4]]]}`
	f := &geo.File{FetchedAt: time.Date(2026, 12, 17, 0, 0, 0, 0, time.UTC), Layers: []geo.LayerData{
		{ID: "council_district", Label: "Portland City Council district", Attribution: "City of Portland",
			Features: []geo.FeatureData{{Name: "4", Geometry: json.RawMessage(square)}}},
	}}
	if err := geo.Save(filepath.Join(dir, geo.FileName), f); err != nil {
		t.Fatal(err)
	}
	var out struct {
		Available bool
		FetchedAt string
		Layers    []geo.LayerInfo
		Areas     *[]geo.Area
	}
	rec = get(t, h, "GET", "/api/locate?lat=45.5&lon=-122.6")
	if rec.Code != http.StatusOK {
		t.Fatalf("lookup: %d %s", rec.Code, rec.Body)
	}
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Error("lookups must not be cached")
	}
	json.Unmarshal(rec.Body.Bytes(), &out)
	if !out.Available || out.FetchedAt != "2026-12-17T00:00:00Z" || len(out.Layers) != 1 || out.Layers[0].Areas != 1 {
		t.Errorf("info = %+v", out)
	}
	if out.Areas == nil || len(*out.Areas) != 1 || (*out.Areas)[0].Name != "4" || (*out.Areas)[0].Layer != "council_district" {
		t.Errorf("areas = %+v", out.Areas)
	}

	// Outside every area: an empty list, not a missing one.
	rec = get(t, h, "GET", "/api/locate?lat=44&lon=-121")
	if !strings.Contains(rec.Body.String(), `"areas":[]`) {
		t.Errorf("no match: %s", rec.Body)
	}

	for _, q := range []string{"lat=45.5", "lat=x&lon=1", "lat=91&lon=0", "lat=NaN&lon=0"} {
		if rec := get(t, h, "GET", "/api/locate?"+q); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: %d", q, rec.Code)
		}
	}

	// Replacing the file is picked up without a restart.
	f.Layers[0].Features[0].Name = "2"
	path := filepath.Join(dir, geo.FileName)
	if err := geo.Save(path, f); err != nil {
		t.Fatal(err)
	}
	later := time.Now().Add(time.Second)
	os.Chtimes(path, later, later)
	if rec := get(t, h, "GET", "/api/locate?lat=45.5&lon=-122.6"); !strings.Contains(rec.Body.String(), `"name":"2"`) {
		t.Errorf("reload: %s", rec.Body)
	}
}
