package web

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/mpKness/civic/internal/crawljob"
	"github.com/mpKness/civic/internal/linking"
	"github.com/mpKness/civic/internal/model"
)

func TestLinksAPI(t *testing.T) {
	ctx := context.Background()
	st := testStore(t) // holds 2026-1, ordinance 190001
	rec := model.SourceRecord{URL: "https://example.test/doc/2", FetchedAt: time.Now(), HTTPStatus: 200, SHA256: "def", AdapterID: "test"}
	if err := st.InsertSourceRecord(ctx, &rec); err != nil {
		t.Fatal(err)
	}
	var jid model.ID
	if err := st.DB().QueryRow(`SELECT id FROM jurisdiction`).Scan(&jid); err != nil {
		t.Fatal(err)
	}
	g := &model.DocumentGraph{
		Document:    model.Document{JurisdictionID: jid, AdapterID: "test", ExternalID: "2026-2", Title: "Change the thing", SourceRecordID: rec.ID},
		Identifiers: []model.DocumentIdentifier{{Scheme: "document_number", Value: "2026-2"}},
		References: []model.Reference{
			{Kind: "ordinance", Value: "190001", Context: "This changes Ordinance 190001."},
			{Kind: "ordinance", Value: "171301", Context: "Ordinance 171301 is old."},
		},
	}
	if err := st.SaveDocument(ctx, g); err != nil {
		t.Fatal(err)
	}
	if _, err := linking.Suggest(ctx, st); err != nil {
		t.Fatal(err)
	}

	m, err := crawljob.New(&stepCrawler{step: make(chan struct{})}, st)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	h := newAdmin(t, st, Options{UI: testUI, Crawls: m})

	var list linkListJSON
	if err := json.Unmarshal(get(t, h, "GET", "/api/links").Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	if len(list.Links) != 1 || list.Counts["suggested"] != 1 {
		t.Fatalf("list = %+v", list)
	}
	l := list.Links[0]
	if l.From.Number != "2026-2" || l.To.Number != "2026-1" || l.Kind != "cites" || !l.To.Stored || l.Evidence != "This changes Ordinance 190001." {
		t.Errorf("link = %+v", l)
	}
	// Signed out, the suggestion is not on the document page.
	pub := New(st, Options{UI: testUI}).Handler()
	if body := get(t, pub, "GET", "/api/documents/2026-2").Body.String(); !strings.Contains(body, `"links":[]`) {
		t.Errorf("public document page shows a suggested link: %s", body)
	}
	if body := get(t, h, "GET", "/api/documents/2026-2").Body.String(); strings.Contains(body, `"links":[]`) {
		t.Errorf("admin document page misses the suggested link: %s", body)
	}
	path := "/api/links/" + itoa(l.ID)

	if w := post(t, h, path, `{"status":"approved","kind":"amends"}`, nil); w.Code != 403 {
		t.Errorf("unguarded write: %d", w.Code)
	}
	for _, bad := range []string{`{"status":"maybe"}`, `{"status":"approved","kind":"befriends"}`, `{"bogus":1}`} {
		if w := post(t, h, path, bad, civic); w.Code != 400 {
			t.Errorf("%s: %d %s", bad, w.Code, w.Body)
		}
	}
	if w := post(t, h, "/api/links/9999", `{"status":"approved"}`, civic); w.Code != 404 {
		t.Errorf("missing link: %d", w.Code)
	}
	w := post(t, h, path, `{"status":"approved","kind":"amends"}`, civic)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"status":"approved"`) || !strings.Contains(w.Body.String(), `"kind":"amends"`) {
		t.Fatalf("approve: %d %s", w.Code, w.Body)
	}

	// Both documents show the link; the citing one shows its references,
	// including the unmatched one.
	var d documentJSON
	if err := json.Unmarshal(get(t, h, "GET", "/api/documents/2026-1").Body.Bytes(), &d); err != nil {
		t.Fatal(err)
	}
	if len(d.Links) != 1 || d.Links[0].Kind != "amends" || d.Links[0].From.Number != "2026-2" {
		t.Errorf("target's links = %+v", d.Links)
	}
	if err := json.Unmarshal(get(t, h, "GET", "/api/documents/2026-2").Body.Bytes(), &d); err != nil {
		t.Fatal(err)
	}
	if len(d.References) != 2 || d.References[0].Status != "stored" || d.References[0].Target != "2026-1" || d.References[1].Status != "unmatched" {
		t.Errorf("references = %+v", d.References)
	}

	// A read-only server refuses decisions.
	ro := newAdmin(t, st, Options{UI: testUI})
	if w := post(t, ro, path, `{"status":"rejected"}`, civic); w.Code != 403 {
		t.Errorf("read-only decide: %d", w.Code)
	}
}

func itoa(id model.ID) string {
	b, _ := json.Marshal(id)
	return string(b)
}
