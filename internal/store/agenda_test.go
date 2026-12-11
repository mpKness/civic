package store

import (
	"context"
	"testing"
	"time"

	"github.com/mpKness/civic/internal/model"
)

func sampleAgenda(f fixture, rec model.ID, items ...string) *model.AgendaGraph {
	day := model.Date{Year: 2026, Month: 11, Day: 12}
	sess := model.AgendaSession{
		Meeting: model.Meeting{BodyID: f.council.ID, Date: day, StartsAt: time.Date(2026, 11, 12, 17, 30, 0, 0, time.UTC),
			AgendaURL: "https://example.test/agenda", ExternalID: "relation-1", SourceRecordID: rec},
		Status: "Adjourned",
	}
	for i, n := range items {
		it := model.AgendaItem{Seq: i + 1, Number: n, Section: "Regular agenda", Title: "Item " + n, SourceRecordID: rec}
		if n == "2026-1" {
			it.DocumentNumber, it.DocumentURL = n, "https://example.test/doc/1"
		}
		sess.Items = append(sess.Items, it)
	}
	return &model.AgendaGraph{URL: "https://example.test/agenda", BodyName: "City Council", Sessions: []model.AgendaSession{sess}}
}

func TestSaveAgenda(t *testing.T) {
	ctx := context.Background()
	s := openTest(t)
	f := setup(t, s)
	must(t, s.SaveDocument(ctx, sampleGraph(f))) // its history adds a meeting on the same day
	day := model.Date{Year: 2026, Month: 11, Day: 12}

	must(t, s.SaveAgenda(ctx, sampleAgenda(f, f.rec.ID, "9", "2026-1", "3")))
	got, err := s.MeetingAgenda(ctx, day, f.council.ID)
	must(t, err)
	if len(got) != 3 || got[0].Item.Number != "9" || got[1].Item.Number != "2026-1" || got[2].Item.Number != "3" {
		t.Fatalf("agenda = %+v", got)
	}
	if got[1].DocumentID == 0 || got[1].DocExternalID != "2026-1" || got[0].DocumentID != 0 {
		t.Errorf("document match = %+v / %+v", got[1], got[0])
	}
	if got[0].SessionStatus != "Adjourned" || got[0].StartsAt.Hour() != 17 {
		t.Errorf("session = %q %v", got[0].SessionStatus, got[0].StartsAt)
	}

	m, err := s.Meeting(ctx, day, "city-council")
	must(t, err)
	if m.AgendaItems != 3 || m.Items != 1 || m.Status != "Adjourned" || m.StartsAt.IsZero() {
		t.Errorf("meeting = %+v", m)
	}

	// A newer fetch replaces the items; an older one is ignored.
	rec2 := f.rec
	rec2.ID, rec2.SHA256 = 0, "def"
	must(t, s.InsertSourceRecord(ctx, &rec2))
	must(t, s.SaveAgenda(ctx, sampleAgenda(f, rec2.ID, "2026-1")))
	must(t, s.SaveAgenda(ctx, sampleAgenda(f, f.rec.ID, "9", "2026-1", "3")))
	got, err = s.MeetingAgenda(ctx, day, f.council.ID)
	must(t, err)
	if len(got) != 1 {
		t.Errorf("after newer fetch: %d items, want 1", len(got))
	}

	// A session that moves to another day leaves no empty meeting behind.
	moved := sampleAgenda(f, rec2.ID, "2026-1")
	moved.Sessions[0].Meeting.Date = model.Date{Year: 2026, Month: 11, Day: 13}
	must(t, s.SaveAgenda(ctx, moved))
	var n int
	must(t, s.db.QueryRowContext(ctx, `SELECT count(*) FROM meeting WHERE external_id = 'relation-1'`).Scan(&n))
	if n != 1 {
		t.Errorf("agenda meetings = %d, want 1", n)
	}
	// The history's own meeting on the old day stays.
	if _, err := s.Meeting(ctx, day, "city-council"); err != nil {
		t.Errorf("history meeting gone: %v", err)
	}

	up, _, err := s.ListMeetings(ctx, MeetingFilter{Since: day, Ascending: true})
	must(t, err)
	if len(up) != 2 || up[0].Date != day {
		t.Errorf("ascending = %+v", up)
	}
}
