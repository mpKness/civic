package web

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"testing"

	"github.com/mpKness/civic/internal/model"
)

func TestSearchAPI(t *testing.T) {
	ctx := context.Background()
	st := testStore(t)
	h := New(st, Options{UI: testUI}).Handler()
	decode := func(path string, v any) {
		t.Helper()
		w := get(t, h, "GET", path)
		if w.Code != 200 {
			t.Fatalf("%s: status %d: %s", path, w.Code, w.Body.String())
		}
		if err := json.Unmarshal(w.Body.Bytes(), v); err != nil {
			t.Fatal(err)
		}
	}
	// A second document whose page text mentions bike lanes and cites 2026-1.
	id, err := st.DocumentIDByExternal(ctx, "test", "2026-1")
	if err != nil {
		t.Fatal(err)
	}
	g, err := st.LoadDocument(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	g2 := &model.DocumentGraph{Document: g.Document}
	g2.Document.ID, g2.Document.ExternalID, g2.Document.Title = 0, "2026-2", "Street improvements"
	g2.Identifiers = []model.DocumentIdentifier{{Scheme: "document_number", Value: "2026-2"}}
	g2.Text = "Adds protected bike lanes on SE Foster. Amends Ordinance 190001."
	g2.References = []model.Reference{{Kind: "ordinance", Value: "190001", SourceRecordID: g.Document.SourceRecordID}}
	if err := st.SaveDocument(ctx, g2); err != nil {
		t.Fatal(err)
	}

	var list documentListJSON
	decode("/api/documents?q=bikes", &list)
	if len(list.Documents) != 1 || list.Documents[0].Number != "2026-2" || !strings.Contains(list.Documents[0].Snippet, "\u0002bike\u0003") {
		t.Errorf("full text: %+v", list.Documents)
	}
	if w := get(t, h, "GET", "/api/documents?q=x&sort=oldest"); w.Code != 400 {
		t.Errorf("bad sort: %d", w.Code)
	}

	var rel relatedJSON
	decode("/api/search/related?q=bikes", &rel)
	if len(rel.Documents) != 1 || rel.Documents[0].Number != "2026-1" || rel.Documents[0].Reasons[0] != "Cited by 2026-2" {
		t.Errorf("related: %+v", rel)
	}
	decode("/api/search/related?q=", &rel)
	if len(rel.Documents) != 0 || rel.Issues == nil {
		t.Errorf("empty related: %+v", rel)
	}

	var n searchNewJSON
	decode("/api/search/new?q=Foster", &n)
	if n.Latest == 0 || n.Count != 0 {
		t.Errorf("first check: %+v", n)
	}
	decode("/api/search/new?q=Foster&after="+strconv.FormatInt(n.Latest, 10), &n)
	if n.Count != 0 {
		t.Errorf("nothing new: %+v", n)
	}
	decode("/api/search/new?q=Foster&after=1", &n)
	if n.Count != 1 || n.New[0].Number != "2026-2" {
		t.Errorf("one new: %+v", n)
	}
	if w := get(t, h, "GET", "/api/search/new?q=x&after=abc"); w.Code != 400 {
		t.Errorf("bad cursor: %d", w.Code)
	}
}
