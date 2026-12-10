package linking

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/mpKness/civic/internal/model"
	"github.com/mpKness/civic/internal/store"
)

func TestIssueTitle(t *testing.T) {
	for _, c := range []struct {
		titles []string
		want   string
	}{
		{[]string{"Adopt the Critical Energy Infrastructure Hub Policy Project (amend Code Titles 33 and 24)",
			"Add Bulk Fuel Terminal Capacity Reduction Regulations Code to reduce Critical Energy Infrastructure Hub fuel storage"}, "Critical Energy Infrastructure Hub"},
		{[]string{"Appoint Ana Lee to the Home Forward Board of Commissioners", "Appoint Bo Kim to the Home Forward Board of Commissioners"}, "Home Forward Board of Commissioners"},
		{[]string{"*Ratify a collective bargaining agreement with the Fire Fighters", "*Ratify a collective bargaining agreement with the Technical Employees"}, "Collective bargaining agreement"},
		{[]string{"Council leadership election process", "Council leadership election process"}, "Council leadership election process"},
		{[]string{"Pay a settlement", "Accept a grant"}, "Accept a grant"}, // nothing shared: the shortest title
	} {
		if got := IssueTitle(c.titles); got != c.want {
			t.Errorf("IssueTitle(%q) = %q, want %q", c.titles, got, c.want)
		}
	}
}

func TestSuggestIssues(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(filepath.Join(t.TempDir(), "civic.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	j := model.Jurisdiction{Slug: "t", Name: "T"}
	must(st.EnsureJurisdiction(ctx, &j))
	council := model.Body{JurisdictionID: j.ID, Slug: "council", Name: "Council"}
	must(st.EnsureBody(ctx, &council))
	rec := model.SourceRecord{URL: "https://example.test/1", FetchedAt: time.Now(), HTTPStatus: 200, SHA256: "a", AdapterID: "test"}
	must(st.InsertSourceRecord(ctx, &rec))
	day := func(d int) model.Date { return model.Date{Year: 2026, Month: 10, Day: d} }
	save := func(ext, title string, days ...int) model.ID {
		g := &model.DocumentGraph{Document: model.Document{JurisdictionID: j.ID, AdapterID: "test", ExternalID: ext, Title: title,
			Department: "Planning", IntroducedByText: "Mayor", SourceRecordID: rec.ID},
			Identifiers: []model.DocumentIdentifier{{Scheme: "document_number", Value: ext}}}
		for _, d := range days {
			g.Events = append(g.Events, model.EventGraph{Event: model.DocumentEvent{BodyID: council.ID, OccurredOn: day(d), ActionRaw: "Continued"},
				Meeting: &model.Meeting{BodyID: council.ID, Date: day(d)}})
		}
		must(st.SaveDocument(ctx, g))
		return g.Document.ID
	}
	a := save("2026-311", "Adopt the Critical Energy Infrastructure Hub Policy Project to reduce natural hazard risk", 1, 8, 15)
	b := save("2026-312", "Add Bulk Fuel Terminal Regulations to reduce Critical Energy Infrastructure Hub fuel storage", 1, 8, 15)
	save("2026-313", "Pay a settlement", 1)
	save("2026-314", "Rename a street", 8)

	res, err := Suggest(ctx, st)
	must(err)
	if res.Issues != 1 || res.IssuesAdded != 1 {
		t.Fatalf("result = %+v", res)
	}
	is, err := st.Issues(ctx, store.IssueSuggested)
	must(err)
	if len(is) != 1 || is[0].Title != "Critical Energy Infrastructure Hub" || len(is[0].Members) != 2 || is[0].Evidence == "" {
		t.Fatalf("issues = %+v", is)
	}
	if is[0].FirstDate != day(1) || is[0].LastDate != day(15) {
		t.Errorf("dates = %s to %s", is[0].FirstDate, is[0].LastDate)
	}
	issue := is[0].ID

	// Rerunning keeps the same suggestion; rejecting it keeps it away.
	res, err = Suggest(ctx, st)
	must(err)
	if res.IssuesAdded != 0 || res.IssuesRemoved != 0 {
		t.Errorf("rerun = %+v", res)
	}
	must(st.DecideIssue(ctx, issue, store.IssueDecision{Status: store.IssueRejected}))
	_, err = Suggest(ctx, st)
	must(err)
	if is, _ := st.Issues(ctx, store.IssueSuggested); len(is) != 0 {
		t.Errorf("rejected issue suggested again: %+v", is)
	}

	// An approved issue holding one of them gets the other suggested as an addition.
	own, err := st.CreateIssue(ctx, "CEI Hub fuel storage", []model.ID{a})
	must(err)
	_, err = Suggest(ctx, st)
	must(err)
	v, err := st.IssueBySlug(ctx, "cei-hub-fuel-storage")
	must(err)
	if v.ID != own || len(v.Members) != 2 {
		t.Fatalf("approved issue = %+v", v)
	}
	var added *store.IssueMember
	for i := range v.Members {
		if v.Members[i].DocumentID == b {
			added = &v.Members[i]
		}
	}
	if added == nil || added.Status != store.IssueSuggested {
		t.Fatalf("addition = %+v", added)
	}
	// Approving the addition; the document then shows the issue.
	must(st.SetIssueMember(ctx, own, b, store.IssueApproved))
	got, err := st.IssuesForDocument(ctx, b)
	must(err)
	if len(got) != 1 || got[0].Title != "CEI Hub fuel storage" {
		t.Errorf("issues for document = %+v", got)
	}
	tl, err := st.IssueTimeline(ctx, own)
	must(err)
	if len(tl) != 6 || tl[0].Date != day(1) || tl[0].BodySlug != "council" {
		t.Errorf("timeline = %+v", tl)
	}
}
