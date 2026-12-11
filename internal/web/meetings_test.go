package web

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/mpKness/civic/internal/model"
	"github.com/mpKness/civic/internal/store"
)

// addAgendas stores the agenda for the test store's Nov 12 meeting (the
// document 2026-1 second, after a procedural item) and an upcoming one
// whose document hasn't been fetched.
func addAgendas(t *testing.T, st *store.Store) {
	t.Helper()
	ctx := context.Background()
	bodies, err := st.Bodies(ctx)
	if err != nil || len(bodies) == 0 {
		t.Fatal(err)
	}
	var council model.ID
	for id := range bodies {
		council = id
	}
	rec := model.SourceRecord{URL: "https://example.test/agenda/2026/11/12", FetchedAt: time.Now(), HTTPStatus: 200, SHA256: "ag", Size: 2, AdapterID: "test"}
	if err := st.InsertSourceRecord(ctx, &rec); err != nil {
		t.Fatal(err)
	}
	save := func(url string, day model.Date, items ...model.AgendaItem) {
		for i := range items {
			items[i].Seq, items[i].SourceRecordID = i+1, rec.ID
		}
		g := &model.AgendaGraph{URL: url, BodyName: "City Council", Sessions: []model.AgendaSession{{
			Meeting: model.Meeting{BodyID: council, Date: day, StartsAt: day.Time().Add(17*time.Hour + 30*time.Minute), AgendaURL: url,
				ExternalID: "relation-" + day.String(), SourceRecordID: rec.ID},
			Items: items,
		}}}
		if err := st.SaveAgenda(ctx, g); err != nil {
			t.Fatal(err)
		}
	}
	save("https://example.test/agenda/2026/11/12", model.Date{Year: 2026, Month: 11, Day: 12},
		model.AgendaItem{Number: "1", Section: "Agenda approval", Title: "Agenda approval", Disposition: "Approved"},
		model.AgendaItem{Number: "2", Section: "Regular agenda", DocumentNumber: "2026-1", DocumentURL: "https://example.test/ordinance/190001",
			Title: "Do a thing", DocType: "ordinance", TimeRequested: "30 minutes", Disposition: "Passed as amended"})
	save("https://example.test/agenda/2026/12/16", model.Date{Year: 2026, Month: 12, Day: 16},
		model.AgendaItem{Number: "1", Section: "Agenda approval", Title: "Agenda approval"},
		model.AgendaItem{Number: "2", Section: "Consent agenda", DocumentNumber: "2026-500", DocumentURL: "https://example.test/report/2026-500",
			Title: "Appoint someone to a committee", DocType: "report"})
}

func TestMeetingAgendaOrder(t *testing.T) {
	st := testStore(t)
	addAgendas(t, st)
	h := New(st, Options{UI: testUI}).Handler()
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

	var m meetingJSON
	decode("/api/meetings/2026-11-12/council", &m)
	if !m.Ordered || len(m.Agenda) != 2 || len(m.Sessions) != 1 {
		t.Fatalf("meeting = %+v", m)
	}
	if a := m.Agenda[0]; a.Number != "1" || a.Document != "" || a.Event != nil || a.Disposition != "Approved" {
		t.Errorf("item 1 = %+v", a)
	}
	// The document item carries its stored document and the history's votes.
	if a := m.Agenda[1]; a.Document != "2026-1" || a.Event == nil || len(a.Event.Motions) != 1 || a.Status != "passed" || a.TimeRequested != "30 minutes" {
		t.Errorf("item 2 = %+v", a)
	}

	var up meetingJSON
	decode("/api/meetings/2026-12-16/council", &up)
	if len(up.Agenda) != 2 || up.Agenda[1].Document != "" || up.Agenda[1].DocumentNumber != "2026-500" ||
		up.Agenda[1].SourceURL != "https://example.test/report/2026-500" {
		t.Errorf("upcoming = %+v", up.Agenda)
	}

	var ml meetingListJSON
	decode("/api/meetings?since=2026-12-01&order=asc&preview=3", &ml)
	if len(ml.Meetings) != 1 {
		t.Fatalf("upcoming list = %+v", ml.Meetings)
	}
	um := ml.Meetings[0]
	if um.AgendaItems != 2 || um.Items != 0 || um.StartsAt != "2026-12-16T17:30:00Z" ||
		len(um.Preview) != 1 || um.Preview[0].Number != "2026-500" || um.Preview[0].Document != "" {
		t.Errorf("upcoming summary = %+v", um)
	}
	if w := get(t, h, "GET", "/api/meetings?order=sideways"); w.Code != 400 {
		t.Errorf("bad order: %d", w.Code)
	}
}

func TestMeetingPreviewWithoutAgenda(t *testing.T) {
	h := New(testStore(t), Options{UI: testUI}).Handler()
	w := get(t, h, "GET", "/api/meetings?order=asc&preview=3")
	var ml meetingListJSON
	if err := json.Unmarshal(w.Body.Bytes(), &ml); err != nil {
		t.Fatal(err)
	}
	if len(ml.Meetings) != 1 || len(ml.Meetings[0].Preview) != 1 || ml.Meetings[0].Preview[0].Document != "2026-1" {
		t.Errorf("meetings = %+v", ml.Meetings)
	}
}
