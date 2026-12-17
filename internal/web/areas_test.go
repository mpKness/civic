package web

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/mpKness/civic/internal/crawljob"
	"github.com/mpKness/civic/internal/model"
	"github.com/mpKness/civic/internal/places"
)

func TestAreasAPI(t *testing.T) {
	ctx := context.Background()
	st := testStore(t)
	rec := model.SourceRecord{URL: "https://example.test/doc/3", FetchedAt: time.Now(), HTTPStatus: 200, SHA256: "ghi", AdapterID: "test"}
	if err := st.InsertSourceRecord(ctx, &rec); err != nil {
		t.Fatal(err)
	}
	var jid model.ID
	if err := st.DB().QueryRow(`SELECT id FROM jurisdiction`).Scan(&jid); err != nil {
		t.Fatal(err)
	}
	g := &model.DocumentGraph{
		Document:    model.Document{JurisdictionID: jid, AdapterID: "test", ExternalID: "2026-3", Title: "Lents street work", SourceRecordID: rec.ID},
		Identifiers: []model.DocumentIdentifier{{Scheme: "document_number", Value: "2026-3"}},
		Places: []model.Place{
			{Kind: model.PlaceNeighborhood, Value: "Lents", Text: "Lents", Context: "Work in Lents.", InTitle: true},
			{Kind: model.PlaceStreet, Value: "SE Foster Rd", Text: "SE Foster Road", Context: "Along SE Foster Road."},
		},
	}
	if err := st.SaveDocument(ctx, g); err != nil {
		t.Fatal(err)
	}
	if _, err := places.Suggest(ctx, st, places.Options{}); err != nil {
		t.Fatal(err)
	}
	m, err := crawljob.New(&stepCrawler{step: make(chan struct{})}, st)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	h := newAdmin(t, st, Options{UI: testUI, Crawls: m})
	pub := New(st, Options{UI: testUI}).Handler()

	if w := get(t, pub, "GET", "/api/areas"); w.Code != 401 && w.Code != 403 {
		t.Errorf("signed-out suggested areas: %d", w.Code)
	}
	var list areaListJSON
	if err := json.Unmarshal(get(t, h, "GET", "/api/areas").Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	if len(list.Areas) != 1 || list.Counts["suggested"] != 1 {
		t.Fatalf("list = %+v", list)
	}
	a := list.Areas[0]
	if a.Layer != "neighborhood" || a.Name != "Lents" || a.Label != "Lents" || a.Document.Number != "2026-3" || a.Origin != "neighborhood" {
		t.Errorf("area = %+v", a)
	}

	// Public document page: places yes, suggested areas no.
	body := get(t, pub, "GET", "/api/documents/2026-3").Body.String()
	if !strings.Contains(body, `"areas":[]`) || !strings.Contains(body, `"value":"SE Foster Rd"`) {
		t.Errorf("public document: %s", body)
	}
	if body := get(t, h, "GET", "/api/documents/2026-3").Body.String(); strings.Contains(body, `"areas":[]`) {
		t.Errorf("admin document misses the suggestion: %s", body)
	}

	path := "/api/areas/" + itoa(a.ID)
	if w := post(t, h, path, `{"status":"approved"}`, nil); w.Code != 403 {
		t.Errorf("unguarded write: %d", w.Code)
	}
	if w := post(t, h, path, `{"status":"maybe"}`, civic); w.Code != 400 {
		t.Errorf("bad status: %d", w.Code)
	}
	if w := post(t, h, "/api/areas/9999", `{"status":"approved"}`, civic); w.Code != 404 {
		t.Errorf("missing: %d", w.Code)
	}
	if w := post(t, pub, path, `{"status":"approved"}`, civic); w.Code != 401 && w.Code != 403 {
		t.Errorf("signed-out decide: %d", w.Code)
	}
	w := post(t, h, path, `{"status":"approved"}`, civic)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"status":"approved"`) {
		t.Fatalf("approve: %d %s", w.Code, w.Body)
	}

	// Approved: public everywhere, and a filter.
	if body := get(t, pub, "GET", "/api/documents/2026-3").Body.String(); !strings.Contains(body, `"name":"Lents"`) {
		t.Errorf("approved area missing on public page: %s", body)
	}
	if body := get(t, pub, "GET", "/api/facets").Body.String(); !strings.Contains(body, `"key":"neighborhood:Lents"`) {
		t.Errorf("facets: %s", body)
	}
	body = get(t, pub, "GET", "/api/documents?area=neighborhood:Lents").Body.String()
	if !strings.Contains(body, `"number":"2026-3"`) || strings.Contains(body, `"number":"2026-1"`) {
		t.Errorf("area filter: %s", body)
	}
	if w := get(t, pub, "GET", "/api/documents?area=Lents"); w.Code != 400 {
		t.Errorf("bad area filter: %d", w.Code)
	}
	var pl areaListJSON
	if err := json.Unmarshal(get(t, pub, "GET", "/api/areas?status=approved").Body.Bytes(), &pl); err != nil {
		t.Fatal(err)
	}
	if len(pl.Areas) != 1 || pl.Counts["suggested"] != 0 {
		t.Errorf("public approved list = %+v", pl)
	}
}
