package web

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/mpKness/civic/internal/model"
	"github.com/mpKness/civic/internal/privacy"
	"github.com/mpKness/civic/internal/store"
)

func testStore(t *testing.T) *store.Store {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(filepath.Join(t.TempDir(), "civic.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	j := model.Jurisdiction{Slug: "testville", Name: "Testville"}
	must(st.EnsureJurisdiction(ctx, &j))
	council := model.Body{JurisdictionID: j.ID, Slug: "council", Name: "City Council"}
	must(st.EnsureBody(ctx, &council))
	green := model.Person{DisplayName: "Pat Green"}
	must(st.EnsurePerson(ctx, &green))
	must(st.AddMembership(ctx, model.Membership{PersonID: green.ID, BodyID: council.ID, Role: "councilor", District: "4", Start: model.Date{Year: 2025, Month: 1, Day: 1}}))
	rec := model.SourceRecord{URL: "https://example.test/doc/1", FetchedAt: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
		HTTPStatus: 200, SHA256: "abc", Size: 3, AdapterID: "test"}
	must(st.InsertSourceRecord(ctx, &rec))
	day := model.Date{Year: 2026, Month: 11, Day: 12}
	g := &model.DocumentGraph{
		Document: model.Document{JurisdictionID: j.ID, AdapterID: "test", ExternalID: "2026-1", DocType: "ordinance",
			Title: "Do a thing", Status: model.StatusPassed, StatusRaw: "Passed", SourceRecordID: rec.ID,
			CanonicalURL: "https://example.test/ordinance/190001", FinalActionDate: day},
		Identifiers: []model.DocumentIdentifier{{Scheme: "document_number", Value: "2026-1"}, {Scheme: "ordinance_number", Value: "190001"}},
		Amendments:  []model.Amendment{{Label: "Green 1", Status: "approved", StatusRaw: "Approved", FileURL: "javascript:alert(1)"}},
		Files:       []model.DocumentFile{{Kind: model.FileExhibit, Label: "Exhibit A", URL: "https://example.test/a.pdf"}},
		Events: []model.EventGraph{{
			Event:    model.DocumentEvent{BodyID: council.ID, OccurredOn: day, Action: model.ActionPassed, ActionRaw: "Passed as amended", NotesRaw: "Note one\n\nNote two"},
			BodyName: "City Council",
			Meeting:  &model.Meeting{BodyID: council.ID, Date: day, AgendaURL: "https://example.test/agenda/2026/11/12"},
			Motions:  []model.Motion{{Kind: "amend", TextRaw: "Motion to amend", MoverNameRaw: "Green", MoverPersonID: green.ID, SeconderNameRaw: "Smith", Result: model.ResultPassed}},
			RollCalls: []model.RollCallGraph{
				{MotionIndex: 0, Votes: []model.Vote{
					{NameRaw: "Green", PersonID: green.ID, Value: model.VoteYes, ValueRaw: "Aye"},
					{NameRaw: "Smith", Value: model.VoteNo, ValueRaw: "Nay"},
				}},
				{MotionIndex: -1, RollCall: model.RollCall{QuestionRaw: "Final passage"}, Votes: []model.Vote{{NameRaw: "Green", PersonID: green.ID, Value: model.VoteYes, ValueRaw: "Aye"}}},
			},
		}},
	}
	must(st.SaveDocument(ctx, g))
	must(st.ReplaceTestimony(ctx, g.Document.ID, rec.URL, []model.Testimony{
		{SubmitterName: "Jane Private", PositionRaw: "Support", SourceRecordID: rec.ID},
		{SubmitterName: "Jo Member", Organization: "Neighbors United", SubmitterKind: model.SubmitterOrganization, PositionRaw: "Oppose", SourceRecordID: rec.ID},
		{SubmitterName: "Sam Quiet", PositionRaw: "Support", SourceRecordID: rec.ID},
	}))
	return st
}

var testUI = fstest.MapFS{
	"index.html":    {Data: []byte("<!doctype html><title>civic</title>")},
	"assets/app.js": {Data: []byte("console.log(1)")},
}

func get(t *testing.T, h http.Handler, method, path string) *httptest.ResponseRecorder {
	t.Helper()
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(method, path, nil))
	return w
}

func TestListDocumentsAPI(t *testing.T) {
	h := New(testStore(t), Options{UI: testUI}).Handler()
	w := get(t, h, "GET", "/api/documents?q=thing")
	if w.Code != 200 || !strings.HasPrefix(w.Header().Get("Content-Type"), "application/json") {
		t.Fatalf("status %d, type %q", w.Code, w.Header().Get("Content-Type"))
	}
	var got documentListJSON
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Documents) != 1 || got.Documents[0].Number != "2026-1" || got.Documents[0].LastActivity != "2026-11-12" {
		t.Errorf("documents = %+v", got.Documents)
	}

	w = get(t, h, "GET", "/api/documents?q=nothing-matches")
	if !strings.Contains(w.Body.String(), `"documents":[]`) {
		t.Errorf("empty list should be [], got %s", w.Body.String())
	}
	for _, bad := range []string{"since=yesterday", "limit=0", "limit=500", "offset=-1"} {
		if w := get(t, h, "GET", "/api/documents?"+bad); w.Code != 400 {
			t.Errorf("%s: status %d, want 400", bad, w.Code)
		}
	}
}

func TestGetDocumentAPI(t *testing.T) {
	h := New(testStore(t), Options{UI: testUI}).Handler()
	for _, key := range []string{"2026-1", "190001"} {
		w := get(t, h, "GET", "/api/documents/"+key)
		if w.Code != 200 {
			t.Fatalf("%s: status %d: %s", key, w.Code, w.Body)
		}
	}
	w := get(t, h, "GET", "/api/documents/2026-1")
	var d documentJSON
	if err := json.Unmarshal(w.Body.Bytes(), &d); err != nil {
		t.Fatal(err)
	}
	if d.SourceURL != "https://example.test/ordinance/190001" || d.FetchedAt != "2026-12-01T00:00:00Z" {
		t.Errorf("source = %q %q", d.SourceURL, d.FetchedAt)
	}
	if len(d.Identifiers) != 2 || d.Identifiers[1].Label != "Ordinance number" {
		t.Errorf("identifiers = %+v", d.Identifiers)
	}
	if len(d.Events) != 1 {
		t.Fatalf("events = %+v", d.Events)
	}
	e := d.Events[0]
	if len(e.Notes) != 2 || len(e.Motions) != 1 || len(e.RollCalls) != 1 || e.RollCalls[0].Question != "Final passage" {
		t.Errorf("event = %+v", e)
	}
	m := e.Motions[0]
	if m.Mover == nil || m.Mover.Unresolved || m.Seconder == nil || !m.Seconder.Unresolved {
		t.Errorf("mover/seconder = %+v %+v", m.Mover, m.Seconder)
	}
	if len(m.RollCalls) != 1 || len(m.RollCalls[0].Groups) != 2 || m.RollCalls[0].Groups[1].Label != "Nay" || m.RollCalls[0].Groups[1].Value != "no" {
		t.Errorf("roll call = %+v", m.RollCalls)
	}
	if d.Amendments[0].URL != "" {
		t.Errorf("non-http amendment URL passed through: %q", d.Amendments[0].URL)
	}
	if d.Testimony.Total != 3 || d.Testimony.Counts[0].Position != "Support" || d.Testimony.Counts[0].Count != 2 {
		t.Errorf("testimony = %+v", d.Testimony)
	}
	if len(d.Testimony.Organizations) != 1 || d.Testimony.Organizations[0].Name != "Neighbors United" || d.Testimony.Private.Total != 2 {
		t.Errorf("testimony groups = %+v", d.Testimony)
	}

	if w := get(t, h, "GET", "/api/documents/9999-9"); w.Code != 404 || !strings.Contains(w.Body.String(), `"error"`) {
		t.Errorf("missing document: %d %s", w.Code, w.Body)
	}
}

func TestPrivateNamesNeverSent(t *testing.T) {
	st := testStore(t)
	body := get(t, New(st, Options{UI: testUI}).Handler(), "GET", "/api/documents/2026-1").Body.String()
	for _, name := range []string{"Jane Private", "Sam Quiet", "Jo Member"} {
		if strings.Contains(body, name) {
			t.Errorf("default policy leaked %q", name)
		}
	}
	if !strings.Contains(body, "Neighbors United") || !strings.Contains(body, `"private":{"total":2`) {
		t.Errorf("expected organization and private count in %s", body)
	}
	body = get(t, New(st, Options{UI: testUI, Policy: privacy.ShowAll{}}).Handler(), "GET", "/api/documents/2026-1").Body.String()
	if !strings.Contains(body, "Jane Private") {
		t.Error("ShowAll should include names")
	}
}

func TestAppServing(t *testing.T) {
	h := New(testStore(t), Options{UI: testUI}).Handler()
	cases := []struct {
		method, path string
		code         int
		contains     string
	}{
		{"GET", "/", 200, "<title>civic</title>"},
		{"GET", "/documents/2026-1", 200, "<title>civic</title>"},
		{"GET", "/assets/app.js", 200, "console.log"},
		{"GET", "/assets/missing.js", 404, ""},
		{"GET", "/api/nope", 404, `"error"`},
		{"POST", "/documents", 403, "X-Civic"},
		{"GET", "/healthz", 200, "ok"},
	}
	for _, c := range cases {
		w := get(t, h, c.method, c.path)
		if w.Code != c.code || !strings.Contains(w.Body.String(), c.contains) {
			t.Errorf("%s %s: %d %q", c.method, c.path, w.Code, w.Body.String())
		}
	}
	if w := get(t, h, "GET", "/assets/app.js"); !strings.Contains(w.Header().Get("Cache-Control"), "immutable") {
		t.Errorf("assets should be cached, got %q", w.Header().Get("Cache-Control"))
	}
	if w := get(t, h, "GET", "/"); w.Header().Get("Content-Security-Policy") == "" {
		t.Error("missing CSP header")
	}

	unbuilt := New(testStore(t), Options{UI: fstest.MapFS{}}).Handler()
	if w := get(t, unbuilt, "GET", "/"); w.Code != 503 || !strings.Contains(w.Body.String(), "npm run build") {
		t.Errorf("unbuilt UI: %d %q", w.Code, w.Body.String())
	}
}

func TestHTTPURL(t *testing.T) {
	for in, want := range map[string]string{
		"https://www.portland.gov/x": "https://www.portland.gov/x",
		"http://a.test/b?c=d":        "http://a.test/b?c=d",
		"javascript:alert(1)":        "",
		"/relative":                  "",
		"":                           "",
		"data:text/html,hi":          "",
	} {
		if got := httpURL(in); got != want {
			t.Errorf("httpURL(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestCouncilorsAndMeetings(t *testing.T) {
	h := New(testStore(t), Options{UI: testUI}).Handler()
	decode := func(path string, v any) {
		t.Helper()
		w := get(t, h, "GET", path)
		if w.Code != 200 {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body)
		}
		if err := json.Unmarshal(w.Body.Bytes(), v); err != nil {
			t.Fatal(err)
		}
	}

	var list councilorListJSON
	decode("/api/councilors", &list)
	if len(list.Councilors) != 1 || list.Councilors[0].Slug != "pat-green" || list.Councilors[0].Votes != 2 || list.Councilors[0].Memberships[0].District != "4" {
		t.Fatalf("councilors = %+v", list)
	}

	var c councilorJSON
	decode("/api/councilors/pat-green", &c)
	st := c.Stats
	// Two yes votes: one 1-1 tie (not counted for majority), one 1-0.
	if st.RollCalls != 2 || st.Values[0] != (voteCountJSON{"yes", 2}) || st.MajorityOf != 1 || st.WithMajority != 1 || st.Moved != 1 || st.Seconded != 0 {
		t.Errorf("stats = %+v", st)
	}
	if len(c.Votes) != 2 || c.Votes[0].Document != "2026-1" || c.Votes[0].Meeting != "/meetings/2026-11-12/council" {
		t.Errorf("votes = %+v", c.Votes)
	}
	decode("/api/councilors/pat-green?since=2026-12-01", &c)
	if c.Stats.RollCalls != 0 || c.Stats.Moved != 0 {
		t.Errorf("filtered stats = %+v", c.Stats)
	}
	if w := get(t, h, "GET", "/api/councilors/nobody"); w.Code != 404 {
		t.Errorf("unknown councilor: %d", w.Code)
	}

	var ml meetingListJSON
	decode("/api/meetings", &ml)
	if len(ml.Meetings) != 1 || ml.Meetings[0].Path != "/meetings/2026-11-12/council" || ml.Meetings[0].Items != 1 || ml.Meetings[0].RollCalls != 2 {
		t.Fatalf("meetings = %+v", ml)
	}
	var m meetingJSON
	decode("/api/meetings/2026-11-12/council", &m)
	if len(m.Agenda) != 1 || m.Agenda[0].Document != "2026-1" || len(m.Agenda[0].Event.Motions) != 1 || m.AgendaURL == "" {
		t.Fatalf("meeting = %+v", m)
	}
	if mv := m.Agenda[0].Event.Motions[0].Mover; mv == nil || mv.Slug != "pat-green" {
		t.Errorf("mover = %+v", mv)
	}
	for _, p := range []string{"/api/meetings/2026-11-13/council", "/api/meetings/not-a-date/council"} {
		if w := get(t, h, "GET", p); w.Code != 404 {
			t.Errorf("%s: %d", p, w.Code)
		}
	}

	var d documentJSON
	decode("/api/documents/2026-1", &d)
	if d.Events[0].Meeting != "/meetings/2026-11-12/council" {
		t.Errorf("document event meeting = %q", d.Events[0].Meeting)
	}
}

func TestAgendaURL(t *testing.T) {
	for in, want := range map[string]string{
		"https://www.portland.gov/":                         "",
		"https://www.portland.gov":                          "",
		"javascript:alert(1)":                               "",
		"https://www.portland.gov/council/agenda/2026/12/2": "https://www.portland.gov/council/agenda/2026/12/2",
	} {
		if got := agendaURL(in); got != want {
			t.Errorf("agendaURL(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestCoverageEndpoint(t *testing.T) {
	var c coverageJSON
	w := get(t, New(testStore(t), Options{UI: testUI}).Handler(), "GET", "/api/coverage")
	if err := json.Unmarshal(w.Body.Bytes(), &c); err != nil {
		t.Fatal(err)
	}
	// No crawl recorded: only what the documents span.
	if len(c.Complete) != 0 || c.Activity == nil || c.Activity.From != "2026-11-12" || c.Documents != 1 || c.LastFetched == "" {
		t.Errorf("coverage = %+v", c)
	}
}
