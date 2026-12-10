package web

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/mpKness/civic/internal/crawljob"
	"github.com/mpKness/civic/internal/store"
)

func TestIssuesAPI(t *testing.T) {
	ctx := context.Background()
	st := testStore(t) // holds 2026-1
	m, err := crawljob.New(&stepCrawler{step: make(chan struct{})}, st)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	h := New(st, Options{UI: testUI, Crawls: m}).Handler()

	if w := post(t, h, "/api/issues", `{"title":"Thing policy","documents":["2026-1"]}`, nil); w.Code != 403 {
		t.Errorf("unguarded create: %d", w.Code)
	}
	if w := post(t, h, "/api/issues", `{"title":"Thing policy","documents":["2099-9"]}`, civic); w.Code != 404 {
		t.Errorf("unknown document: %d", w.Code)
	}
	if w := post(t, h, "/api/issues", `{"title":"  ","documents":[]}`, civic); w.Code != 400 {
		t.Errorf("empty title: %d", w.Code)
	}
	w := post(t, h, "/api/issues", `{"title":"Thing policy","documents":["2026-1"]}`, civic)
	if w.Code != 200 {
		t.Fatalf("create: %d %s", w.Code, w.Body)
	}
	var is issueJSON
	if err := json.Unmarshal(w.Body.Bytes(), &is); err != nil {
		t.Fatal(err)
	}
	if is.Slug != "thing-policy" || is.Status != "approved" || len(is.Documents) != 1 || len(is.Timeline) != 1 ||
		is.Timeline[0].Meeting != "/meetings/2026-11-12/council" || is.Timeline[0].Number != "2026-1" {
		t.Errorf("issue = %+v", is)
	}
	path := "/api/issues/" + itoa(is.ID)
	w = post(t, h, path, `{"title":"Thing policy, 2026","summary":"What the council did about the thing."}`, civic)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"summary":"What the council did about the thing."`) || !strings.Contains(w.Body.String(), `"slug":"thing-policy"`) {
		t.Errorf("rename: %d %s", w.Code, w.Body)
	}
	if w := post(t, h, path, `{"status":"rejected"}`, civic); w.Code != 400 {
		t.Errorf("rejecting an approved issue: %d", w.Code)
	}

	// The document page lists the issue; the issue page by slug.
	if body := get(t, h, "GET", "/api/documents/2026-1").Body.String(); !strings.Contains(body, `"issues":[{"slug":"thing-policy","title":"Thing policy, 2026"}]`) {
		t.Errorf("document issues: %s", body)
	}
	if w := get(t, h, "GET", "/api/issues/thing-policy"); w.Code != 200 {
		t.Errorf("by slug: %d", w.Code)
	}
	if w := get(t, h, "GET", "/api/issues/nope"); w.Code != 404 {
		t.Errorf("missing: %d", w.Code)
	}

	// Removing the document, then deleting the issue.
	w = post(t, h, path+"/documents", `{"number":"2026-1","status":"rejected"}`, civic)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"documents":[]`) {
		t.Errorf("remove member: %d %s", w.Code, w.Body)
	}
	other, err := st.CreateIssue(ctx, "Other", nil)
	if err != nil {
		t.Fatal(err)
	}
	if w := post(t, h, path+"/merge", `{"from":`+itoa(other)+`}`, civic); w.Code != 200 {
		t.Errorf("merge: %d %s", w.Code, w.Body)
	}
	if w := post(t, h, path+"/delete", ``, civic); w.Code != 200 {
		t.Errorf("delete: %d %s", w.Code, w.Body)
	}
	var list struct{ Issues []issueJSON }
	if err := json.Unmarshal(get(t, h, "GET", "/api/issues?status=all").Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	if len(list.Issues) != 0 {
		t.Errorf("issues left: %+v", list.Issues)
	}
	if _, err := st.IssueBySlug(ctx, "other"); err != store.ErrNotFound {
		t.Errorf("merged issue still there: %v", err)
	}

	ro := New(st, Options{UI: testUI}).Handler()
	if w := post(t, ro, "/api/issues", `{"title":"X","documents":[]}`, civic); w.Code != 403 {
		t.Errorf("read-only create: %d", w.Code)
	}
}
