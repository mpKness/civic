package web

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/mpKness/civic/internal/crawljob"
	"github.com/mpKness/civic/internal/linking"
	"github.com/mpKness/civic/internal/model"
)

func TestIssueFromSearchAPI(t *testing.T) {
	ctx := context.Background()
	st := testStore(t) // holds 2026-1
	addRegion(t, st)   // marks the test council as one
	m, err := crawljob.New(&stepCrawler{step: make(chan struct{})}, st)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	h := newAdmin(t, st, Options{UI: testUI, Crawls: m})
	public := New(st, Options{UI: testUI, Crawls: m}).Handler()
	decode := func(body string) (is issueJSON) {
		t.Helper()
		if err := json.Unmarshal([]byte(body), &is); err != nil {
			t.Fatal(err)
		}
		return is
	}

	for _, bad := range []string{`{"q":"  "}`, `{"q":"-thing"}`, `{"q":"x","topic":"nope"}`, `{"q":"x","area":"nope"}`, `{"q":"x","council":"nope"}`} {
		if w := post(t, h, "/api/issues", `{"title":"Bikes","documents":["2026-1"],"search":`+bad+`}`, civic); w.Code != 400 {
			t.Errorf("search %s: %d", bad, w.Code)
		}
	}
	w := post(t, h, "/api/issues", `{"title":"Bikes","documents":["2026-1"],"search":{"q":"bikes","topic":"transportation","council":"council"}}`, civic)
	if w.Code != 200 {
		t.Fatalf("create: %d %s", w.Code, w.Body)
	}
	is := decode(w.Body.String())
	if len(is.Searches) != 1 || is.Searches[0].Q != "bikes" || is.Searches[0].TopicLabel != "Transportation" || is.Searches[0].Council != "council" {
		t.Fatalf("searches = %+v", is.Searches)
	}

	// Two new documents say "bike"; only one is on the topic.
	id, err := st.DocumentIDByExternal(ctx, "test", "2026-1")
	if err != nil {
		t.Fatal(err)
	}
	g, err := st.LoadDocument(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	for ext, title := range map[string]string{"2026-2": "Street improvements", "2026-3": "Accept a gift"} {
		n := &model.DocumentGraph{Document: g.Document, Text: "Adds bike lanes."}
		n.Document.ID, n.Document.ExternalID, n.Document.Title, n.Document.Department = 0, ext, title, ""
		n.Identifiers = []model.DocumentIdentifier{{Scheme: "document_number", Value: ext}}
		if err := st.SaveDocument(ctx, n); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := linking.Suggest(ctx, st); err != nil {
		t.Fatal(err)
	}
	var adds struct{ Issues []issueAdditionsJSON }
	if err := json.Unmarshal(get(t, h, "GET", "/api/issue-additions").Body.Bytes(), &adds); err != nil {
		t.Fatal(err)
	}
	if len(adds.Issues) != 1 || len(adds.Issues[0].Documents) != 1 || adds.Issues[0].Documents[0].Number != "2026-2" {
		t.Errorf("additions = %+v", adds)
	}

	// Visitors see neither the searches nor what they suggest.
	if body := get(t, public, "GET", "/api/issues/bikes").Body.String(); strings.Contains(body, "searches") || strings.Contains(body, "2026-2") {
		t.Errorf("public issue: %s", body)
	}
	for _, p := range []string{"/api/issue-additions", "/api/issue-titles"} {
		if w := get(t, public, "GET", p); w.Code == 200 {
			t.Errorf("%s is public", p)
		}
	}
	path := "/api/issues/" + itoa(is.ID)
	for _, p := range []string{path + "/add", path + "/searches/1", path + "/searches/1/delete"} {
		if w := post(t, public, p, `{}`, civic); w.Code == 200 {
			t.Errorf("%s is public", p)
		}
	}

	// Results left out while picking are not suggested by anything.
	w = post(t, h, path+"/add", `{"documents":[],"leftOut":["2026-1","2026-2"]}`, civic)
	if is = decode(w.Body.String()); w.Code != 200 || len(is.Documents) != 1 || is.Documents[0].Number != "2026-1" {
		t.Errorf("left out: %d %+v", w.Code, is.Documents)
	}

	// Adding to the issue, then editing and turning off the search.
	w = post(t, h, path+"/add", `{"documents":["2026-2","2026-3"],"search":{"q":"gift"}}`, civic)
	if is = decode(w.Body.String()); w.Code != 200 || len(is.Documents) != 3 || len(is.Searches) != 2 {
		t.Errorf("add: %d %+v", w.Code, is)
	}
	sp := path + "/searches/" + itoa(is.Searches[1].ID)
	if w = post(t, h, sp, `{"q":"gifts OR grants"}`, civic); w.Code != 200 || decode(w.Body.String()).Searches[1].Q != "gifts OR grants" {
		t.Errorf("edit: %d %s", w.Code, w.Body)
	}
	if w = post(t, h, sp+"/delete", ``, civic); w.Code != 200 || len(decode(w.Body.String()).Searches) != 1 {
		t.Errorf("turn off: %d %s", w.Code, w.Body)
	}
	if w = post(t, h, sp+"/delete", ``, civic); w.Code != 404 {
		t.Errorf("turn off twice: %d", w.Code)
	}
}
