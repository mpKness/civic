package store

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/mpKness/civic/internal/model"
)

func openTest(t *testing.T) *Store {
	t.Helper()
	s, err := Open(filepath.Join(t.TempDir(), "civic.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestOpenIsIdempotent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "civic.db")
	for i := 0; i < 2; i++ {
		s, err := Open(path)
		if err != nil {
			t.Fatalf("open %d: %v", i, err)
		}
		s.Close()
	}
}

func TestMemory(t *testing.T) {
	s, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	j := model.Jurisdiction{Slug: "x", Name: "X"}
	if err := s.EnsureJurisdiction(context.Background(), &j); err != nil {
		t.Fatal(err)
	}
}

type fixture struct {
	j       model.Jurisdiction
	council model.Body
	green   model.Person
	rec     model.SourceRecord
}

func setup(t *testing.T, s *Store) fixture {
	t.Helper()
	ctx := context.Background()
	f := fixture{
		j:     model.Jurisdiction{Slug: "testville", Name: "Testville", Kind: "city"},
		green: model.Person{DisplayName: "Pat Green", SortName: "Green, Pat"},
	}
	must(t, s.EnsureJurisdiction(ctx, &f.j))
	f.council = model.Body{JurisdictionID: f.j.ID, Slug: "city-council", Name: "City Council", Kind: "council"}
	must(t, s.EnsureBody(ctx, &f.council))
	must(t, s.EnsurePerson(ctx, &f.green))
	f.rec = model.SourceRecord{URL: "https://example.test/doc/1", FinalURL: "https://example.test/doc/1",
		FetchedAt: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), HTTPStatus: 200, ContentType: "text/html",
		SHA256: "abc", Size: 3, AdapterID: "test", PageKind: "document"}
	must(t, s.InsertSourceRecord(ctx, &f.rec))
	return f
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func sampleGraph(f fixture) *model.DocumentGraph {
	return &model.DocumentGraph{
		Document: model.Document{
			JurisdictionID: f.j.ID, AdapterID: "test", ExternalID: "2026-1", DocType: "ordinance",
			Title: "Do a thing", Status: model.StatusPassed, StatusRaw: "Passed", SourceRecordID: f.rec.ID,
			FinalActionDate: model.Date{Year: 2026, Month: 11, Day: 12},
		},
		Identifiers: []model.DocumentIdentifier{{Scheme: "document_number", Value: "2026-1"}, {Scheme: "ordinance_number", Value: "190001"}},
		Amendments:  []model.Amendment{{Label: "Green 1", Status: "approved", StatusRaw: "Approved amendment"}},
		Files:       []model.DocumentFile{{Kind: model.FileExhibit, Label: "Exhibit A", URL: "https://example.test/a.pdf"}},
		Events: []model.EventGraph{{
			Event:    model.DocumentEvent{BodyID: f.council.ID, OccurredOn: model.Date{Year: 2026, Month: 11, Day: 12}, Action: model.ActionPassed, ActionRaw: "Passed as amended"},
			BodyName: "City Council",
			Meeting:  &model.Meeting{BodyID: f.council.ID, Date: model.Date{Year: 2026, Month: 11, Day: 12}, AgendaURL: "https://example.test/agenda"},
			Motions: []model.Motion{{Kind: "amend", AmendmentLabel: "Green 1", MoverNameRaw: "Green", MoverPersonID: f.green.ID,
				SeconderNameRaw: "Smith", Result: model.ResultPassed}},
			RollCalls: []model.RollCallGraph{
				{MotionIndex: 0, Votes: []model.Vote{
					{NameRaw: "Green", PersonID: f.green.ID, Value: model.VoteYes, ValueRaw: "Aye"},
					{NameRaw: "Smith", Value: model.VoteNo, ValueRaw: "Nay"},
				}},
				{MotionIndex: -1, RollCall: model.RollCall{QuestionRaw: "Final passage"}, Votes: []model.Vote{{NameRaw: "Green", PersonID: f.green.ID, Value: model.VoteYes}}},
			},
		}},
	}
}

func TestSaveAndLoadDocument(t *testing.T) {
	ctx := context.Background()
	s := openTest(t)
	f := setup(t, s)
	g := sampleGraph(f)
	must(t, s.SaveDocument(ctx, g))

	ids, err := s.FindDocuments(ctx, "190001")
	must(t, err)
	if len(ids) != 1 || ids[0] != g.Document.ID {
		t.Fatalf("FindDocuments(190001) = %v, want [%d]", ids, g.Document.ID)
	}
	got, err := s.LoadDocument(ctx, ids[0])
	must(t, err)
	if got.Document.Title != "Do a thing" || got.Document.Status != model.StatusPassed || got.Document.FinalActionDate.String() != "2026-11-12" {
		t.Errorf("document = %+v", got.Document)
	}
	if got.Identifier("ordinance_number") != "190001" {
		t.Errorf("identifiers = %+v", got.Identifiers)
	}
	if len(got.Events) != 1 {
		t.Fatalf("events = %d", len(got.Events))
	}
	ev := got.Events[0]
	if ev.BodyName != "City Council" || ev.Meeting == nil || ev.Meeting.Date.String() != "2026-11-12" {
		t.Errorf("event = %+v meeting = %+v", ev.Event, ev.Meeting)
	}
	if len(ev.Motions) != 1 || ev.Motions[0].AmendmentID != got.Amendments[0].ID || ev.Motions[0].MoverPersonID != f.green.ID {
		t.Errorf("motions = %+v", ev.Motions)
	}
	if len(ev.RollCalls) != 2 || ev.RollCalls[0].MotionIndex != 0 || ev.RollCalls[1].MotionIndex != -1 {
		t.Fatalf("roll calls = %+v", ev.RollCalls)
	}
	if v := ev.RollCalls[0].Votes; len(v) != 2 || v[1].PersonID != 0 || v[1].Value != model.VoteNo {
		t.Errorf("votes = %+v", v)
	}
	// Provenance defaults to the document's record.
	if ev.Event.SourceRecordID != f.rec.ID || ev.RollCalls[0].Votes[0].SourceRecordID != f.rec.ID {
		t.Errorf("provenance not set")
	}
}

func TestResaveKeepsIDAndIssueLinks(t *testing.T) {
	ctx := context.Background()
	s := openTest(t)
	f := setup(t, s)
	g := sampleGraph(f)
	must(t, s.SaveDocument(ctx, g))
	docID := g.Document.ID

	issue := model.Issue{Slug: "thing", Title: "The thing"}
	must(t, s.EnsureIssue(ctx, &issue))
	must(t, s.LinkIssueDocument(ctx, model.IssueDocument{IssueID: issue.ID, DocumentID: docID}))

	// Mark the exhibit as downloaded, then re-parse.
	_, err := s.DB().Exec(`UPDATE document_file SET fetched_record_id = ? WHERE document_id = ?`, f.rec.ID, docID)
	must(t, err)

	g2 := sampleGraph(f)
	g2.Document.Title = "Do a thing (amended)"
	g2.Events[0].RollCalls = g2.Events[0].RollCalls[:1]
	must(t, s.SaveDocument(ctx, g2))
	if g2.Document.ID != docID {
		t.Fatalf("document id changed %d -> %d", docID, g2.Document.ID)
	}
	got, err := s.LoadDocument(ctx, docID)
	must(t, err)
	if got.Document.Title != "Do a thing (amended)" || len(got.Events[0].RollCalls) != 1 {
		t.Errorf("re-save not applied: %+v", got.Document)
	}
	if got.Files[0].FetchedRecordID != f.rec.ID {
		t.Errorf("fetched file pointer lost")
	}
	issues, err := s.IssuesForDocument(ctx, docID)
	must(t, err)
	if len(issues) != 1 {
		t.Errorf("issue link lost: %v", issues)
	}
	var n int
	must(t, s.DB().QueryRow(`SELECT count(*) FROM vote`).Scan(&n))
	if n != 2 {
		t.Errorf("stale votes left behind: %d", n)
	}
	must(t, s.DB().QueryRow(`SELECT count(*) FROM meeting`).Scan(&n))
	if n != 1 {
		t.Errorf("meeting duplicated: %d", n)
	}
}

func TestAliasesAndSourceRecords(t *testing.T) {
	ctx := context.Background()
	s := openTest(t)
	f := setup(t, s)
	a := model.PersonAlias{PersonID: f.green.ID, BodyID: f.council.ID, Alias: "Green", ValidFrom: model.Date{Year: 2025, Month: 1, Day: 1}}
	must(t, s.AddAlias(ctx, a))
	must(t, s.AddAlias(ctx, a)) // idempotent
	al, err := s.Aliases(ctx, f.council.ID)
	must(t, err)
	if len(al) != 1 || al[0].ValidFrom.String() != "2025-01-01" {
		t.Errorf("aliases = %+v", al)
	}

	newer := f.rec
	newer.ID = 0
	newer.FetchedAt = f.rec.FetchedAt.Add(time.Hour)
	newer.SHA256 = "def"
	must(t, s.InsertSourceRecord(ctx, &newer))
	failed := newer
	failed.ID, failed.HTTPStatus, failed.FetchedAt = 0, 500, newer.FetchedAt.Add(time.Hour)
	must(t, s.InsertSourceRecord(ctx, &failed))

	got, err := s.LatestSourceRecord(ctx, f.rec.URL)
	must(t, err)
	if got.ID != newer.ID || got.SHA256 != "def" {
		t.Errorf("latest = %+v, want id %d", got, newer.ID)
	}
	all, err := s.LatestSourceRecords(ctx, "test")
	must(t, err)
	if len(all) != 1 || all[0].ID != newer.ID {
		t.Errorf("LatestSourceRecords = %+v", all)
	}
	if _, err := s.LatestSourceRecord(ctx, "https://nope"); err != ErrNotFound {
		t.Errorf("want ErrNotFound, got %v", err)
	}
}

func TestTestimony(t *testing.T) {
	ctx := context.Background()
	s := openTest(t)
	f := setup(t, s)
	g := sampleGraph(f)
	must(t, s.SaveDocument(ctx, g))
	items := []model.Testimony{
		{SubmitterName: "A Person", Position: model.PositionSupport, PositionRaw: "Support", Channel: "written", SourceRecordID: f.rec.ID},
		{SubmitterName: "B Org", Organization: "B Org", SubmitterKind: model.SubmitterOrganization, Position: model.PositionOppose, SourceRecordID: f.rec.ID},
	}
	must(t, s.ReplaceTestimony(ctx, g.Document.ID, f.rec.URL, items))
	must(t, s.ReplaceTestimony(ctx, g.Document.ID, f.rec.URL, items[:1]))
	got, err := s.Testimony(ctx, g.Document.ID)
	must(t, err)
	if len(got) != 1 || got[0].SubmitterName != "A Person" {
		t.Errorf("testimony = %+v", got)
	}
}
