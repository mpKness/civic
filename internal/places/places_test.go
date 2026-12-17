package places

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mpKness/civic/internal/geo"
	"github.com/mpKness/civic/internal/model"
	"github.com/mpKness/civic/internal/store"
)

func square(x0, y0, x1, y1 float64) json.RawMessage {
	return json.RawMessage(fmt.Sprintf(`{"type":"Polygon","coordinates":[[[%g,%g],[%g,%g],[%g,%g],[%g,%g],[%g,%g]]]}`,
		x0, y0, x1, y0, x1, y1, x0, y1, x0, y0))
}

// A city with two districts side by side and a neighborhood in district 1.
func testBoundaries(t *testing.T) *geo.Index {
	t.Helper()
	ix, err := geo.NewIndex(&geo.File{Layers: []geo.LayerData{
		{ID: "council_district", Features: []geo.FeatureData{
			{Name: "1", Geometry: square(-122.7, 45.4, -122.6, 45.6)},
			{Name: "2", Geometry: square(-122.6, 45.4, -122.5, 45.6)},
		}},
		{ID: "neighborhood", Features: []geo.FeatureData{
			{Name: "MT. SCOTT-ARLETA", Geometry: square(-122.7, 45.4, -122.65, 45.5), Extra: map[string]string{"jurisdiction": "PORTLAND"}},
			{Name: "LINNTON/FOREST PARK SHARED", Geometry: square(-122.7, 45.4, -122.65, 45.5)},
			{Name: "Lake Oswego Thing", Geometry: square(-122.7, 45.4, -122.65, 45.5), Extra: map[string]string{"jurisdiction": "Lake Oswego"}},
		}},
		{ID: "city", Features: []geo.FeatureData{
			{Name: "Portland", Geometry: square(-122.7, 45.4, -122.5, 45.6)},
			{Name: "Gresham", Geometry: square(-122.5, 45.4, -122.4, 45.6)},
		}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	return ix
}

type fakeGeocoder struct {
	points map[string][2]float64
	fail   bool
	calls  int
}

func (*fakeGeocoder) Name() string { return "fake" }

func (f *fakeGeocoder) Geocode(_ context.Context, address string) (store.Geocode, error) {
	f.calls++
	if f.fail {
		return store.Geocode{}, errors.New("network down")
	}
	p, ok := f.points[address]
	if !ok {
		return store.Geocode{Query: address}, nil
	}
	return store.Geocode{Query: address, Matched: true, Lon: p[0], Lat: p[1], Address: strings.ToUpper(address)}, nil
}

func testStore(t *testing.T, places ...model.Place) (*store.Store, model.ID) {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(filepath.Join(t.TempDir(), "civic.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	j := model.Jurisdiction{Slug: "pdx", Name: "Portland"}
	if err := st.EnsureJurisdiction(ctx, &j); err != nil {
		t.Fatal(err)
	}
	rec := model.SourceRecord{URL: "https://example.test/doc/1", FetchedAt: time.Now(), HTTPStatus: 200, SHA256: "abc", AdapterID: "test"}
	if err := st.InsertSourceRecord(ctx, &rec); err != nil {
		t.Fatal(err)
	}
	g := &model.DocumentGraph{
		Document: model.Document{JurisdictionID: j.ID, AdapterID: "test", ExternalID: "2026-9", Title: "Foreclose on 100 SE Main St", SourceRecordID: rec.ID},
		Places:   places,
	}
	if err := st.SaveDocument(ctx, g); err != nil {
		t.Fatal(err)
	}
	return st, g.Document.ID
}

func areaKeys(t *testing.T, st *store.Store) map[string]store.DocumentAreaView {
	t.Helper()
	as, err := st.DocumentAreas(context.Background(), store.AreaFilter{})
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]store.DocumentAreaView{}
	for _, a := range as {
		out[a.Layer+":"+a.Name] = a
	}
	return out
}

func TestSuggest(t *testing.T) {
	ctx := context.Background()
	st, _ := testStore(t,
		model.Place{Kind: model.PlaceAddress, Value: "100 SE Main St", Text: "100 SE Main St.", Context: "The lien is on 100 SE Main St.", InTitle: true},
		model.Place{Kind: model.PlaceAddress, Value: "5 E Elsewhere Ave", Context: "In Gresham."},
		model.Place{Kind: model.PlaceAddress, Value: "9 N Nowhere St", Context: "Not found."},
		model.Place{Kind: model.PlaceStreet, Value: "SE Stark St"},
		model.Place{Kind: model.PlaceNeighborhood, Value: "Cully", Context: "In Cully."},
		model.Place{Kind: model.PlaceArea, Value: "Central Eastside", Context: "Central Eastside."},
		model.Place{Kind: model.PlaceDistrict, Value: "2", Context: "District 2."},
		model.Place{Kind: model.PlaceCitywide, Value: "citywide", Context: "Applies citywide."},
	)
	gc := &fakeGeocoder{points: map[string][2]float64{
		"100 SE Main St, Portland, OR":    {-122.68, 45.45}, // district 1, Mt. Scott-Arleta
		"5 E Elsewhere Ave, Portland, OR": {-122.45, 45.5},  // Gresham
	}}
	o := Options{Boundaries: testBoundaries(t), Geocoder: gc, Neighborhoods: []string{"Cully", "Mt. Scott-Arleta"}}
	res, err := Suggest(ctx, st, o)
	if err != nil {
		t.Fatal(err)
	}
	if res.Addresses != 3 || res.Looked != 3 || res.Placed != 1 || res.NoMatch != 2 || res.Failed != 0 {
		t.Errorf("result = %+v", res)
	}
	got := areaKeys(t, st)
	for _, k := range []string{"council_district:1", "neighborhood:Mt. Scott-Arleta", "neighborhood:Cully", "area:Central Eastside", "council_district:2", "citywide:Citywide"} {
		if _, ok := got[k]; !ok {
			t.Errorf("missing %s; got %v", k, got)
		}
	}
	if len(got) != 6 {
		t.Errorf("got %d areas, want 6: %v", len(got), got)
	}
	d1 := got["council_district:1"]
	if d1.Origin != "address" || d1.Score != 1.0 || !strings.Contains(d1.Evidence, "100 SE Main St is in council district 1") || d1.Status != "suggested" {
		t.Errorf("district 1 = %+v", d1)
	}

	// A second run uses the cache: no lookups.
	gc.calls = 0
	res, err = Suggest(ctx, st, o)
	if err != nil {
		t.Fatal(err)
	}
	if gc.calls != 0 || res.Cached != 3 || res.Added != 0 || res.Removed != 0 {
		t.Errorf("second run: calls %d, %+v", gc.calls, res)
	}

	// Rejected suggestions stay rejected; approved ones stay approved.
	if err := st.DecideArea(ctx, got["citywide:Citywide"].ID, store.LinkRejected, "test"); err != nil {
		t.Fatal(err)
	}
	if err := st.DecideArea(ctx, d1.ID, store.LinkApproved, "test"); err != nil {
		t.Fatal(err)
	}
	if _, err := Suggest(ctx, st, o); err != nil {
		t.Fatal(err)
	}
	got = areaKeys(t, st)
	if got["citywide:Citywide"].Status != "rejected" || got["council_district:1"].Status != "approved" {
		t.Errorf("decisions not kept: %+v", got)
	}

	// Approved areas filter the document list.
	docs, _, err := st.ListDocuments(ctx, store.DocumentFilter{AreaLayer: "council_district", AreaName: "1"})
	if err != nil || len(docs) != 1 {
		t.Errorf("filter district 1: %v %v", docs, err)
	}
	docs, _, _ = st.ListDocuments(ctx, store.DocumentFilter{AreaLayer: "council_district", AreaName: "2"})
	if len(docs) != 0 {
		t.Errorf("district 2 is only suggested, but listed: %v", docs)
	}
	facets, err := st.ApprovedAreas(ctx)
	if err != nil || len(facets) != 1 || facets[0].Name != "1" || facets[0].Documents != 1 {
		t.Errorf("facets = %+v, %v", facets, err)
	}
}

func TestSuggestWithoutBoundariesOrNetwork(t *testing.T) {
	ctx := context.Background()
	st, _ := testStore(t,
		model.Place{Kind: model.PlaceAddress, Value: "1 SE A St"},
		model.Place{Kind: model.PlaceAddress, Value: "2 SE B St"},
		model.Place{Kind: model.PlaceAddress, Value: "3 SE C St"},
		model.Place{Kind: model.PlaceAddress, Value: "4 SE D St"},
		model.Place{Kind: model.PlaceNeighborhood, Value: "Cully"},
	)
	gc := &fakeGeocoder{fail: true}
	res, err := Suggest(ctx, st, Options{Geocoder: gc})
	if err != nil {
		t.Fatal(err)
	}
	if gc.calls != 3 || res.Failed != 3 || res.Stopped == nil || res.Suggestions != 1 {
		t.Errorf("calls %d, result %+v", gc.calls, res)
	}
	// Failures are not cached; a working geocoder without boundaries caches
	// matches but can't place them.
	gc = &fakeGeocoder{points: map[string][2]float64{"1 SE A St, Portland, OR": {-122.68, 45.45}}}
	res, err = Suggest(ctx, st, Options{Geocoder: gc})
	if err != nil {
		t.Fatal(err)
	}
	if gc.calls != 4 || !res.NoBoundaries || res.Placed != 0 {
		t.Errorf("calls %d, result %+v", gc.calls, res)
	}
	g, err := st.CachedGeocode(ctx, "1 SE A St, Portland, OR")
	if err != nil || g == nil || !g.Matched || g.Source != "fake" {
		t.Errorf("cache = %+v, %v", g, err)
	}
}

func TestNeighborhoodName(t *testing.T) {
	canon := map[string]string{key("Mt. Scott-Arleta"): "Mt. Scott-Arleta", key("St. Johns"): "St. Johns", key("Sullivan's Gulch"): "Sullivan's Gulch"}
	for in, want := range map[string]string{
		"MT. SCOTT-ARLETA": "Mt. Scott-Arleta", "ST JOHNS": "St. Johns", "SULLIVAN'S GULCH NEIGHBORHOOD ASSOCIATION": "Sullivan's Gulch",
		"LINNTON/FOREST PARK": "", "UNCLAIMED #3": "", "GARDEN HOME": "",
	} {
		got, ok := neighborhoodName(in, canon)
		if got != want || ok != (want != "") {
			t.Errorf("neighborhoodName(%q) = %q, %v; want %q", in, got, ok, want)
		}
	}
}

func TestCensus(t *testing.T) {
	var gotQuery, gotUA string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotQuery, gotUA = r.URL.Query().Get("address"), r.UserAgent()
		if r.URL.Query().Get("benchmark") == "" || r.URL.Query().Get("format") != "json" {
			http.Error(w, "bad", 400)
			return
		}
		if strings.HasPrefix(gotQuery, "9 ") {
			fmt.Fprint(w, `{"result":{"input":{},"addressMatches":[]}}`)
			return
		}
		if strings.HasPrefix(gotQuery, "500 ") {
			http.Error(w, "oops", 500)
			return
		}
		fmt.Fprint(w, `{"result":{"addressMatches":[{"matchedAddress":"7250 NE LOMBARD ST, PORTLAND, OR, 97218","coordinates":{"x":-122.59,"y":45.57}}]}}`)
	}))
	defer srv.Close()
	c := &Census{URL: srv.URL, UserAgent: "civic-test", Interval: time.Millisecond}
	ctx := context.Background()
	g, err := c.Geocode(ctx, "7250 NE Lombard St, Portland, OR")
	if err != nil {
		t.Fatal(err)
	}
	if !g.Matched || g.Lon != -122.59 || g.Lat != 45.57 || g.Address != "7250 NE LOMBARD ST, PORTLAND, OR, 97218" || gotUA != "civic-test" || gotQuery != "7250 NE Lombard St, Portland, OR" {
		t.Errorf("got %+v (ua %q, query %q)", g, gotUA, gotQuery)
	}
	if g, err := c.Geocode(ctx, "9 N Nowhere St, Portland, OR"); err != nil || g.Matched {
		t.Errorf("no match: %+v, %v", g, err)
	}
	if _, err := c.Geocode(ctx, "500 Error St, Portland, OR"); err == nil {
		t.Error("HTTP 500 should be an error")
	}
}
