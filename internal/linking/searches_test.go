package linking

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mpKness/civic/internal/model"
	"github.com/mpKness/civic/internal/store"
)

func TestSuggestFromSearches(t *testing.T) {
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
	var js [2]model.Jurisdiction
	for i, slug := range []string{"a", "b"} {
		js[i] = model.Jurisdiction{Slug: slug, Name: slug}
		must(st.EnsureJurisdiction(ctx, &js[i]))
	}
	rec := model.SourceRecord{URL: "https://example.test/1", FetchedAt: time.Now(), HTTPStatus: 200, SHA256: "a", AdapterID: "test"}
	must(st.InsertSourceRecord(ctx, &rec))
	saveIn := func(j model.Jurisdiction, ext, title, text string) model.ID {
		g := &model.DocumentGraph{Document: model.Document{JurisdictionID: j.ID, AdapterID: "test", ExternalID: ext, Title: title, SourceRecordID: rec.ID},
			Identifiers: []model.DocumentIdentifier{{Scheme: "document_number", Value: ext}}, Text: text}
		must(st.SaveDocument(ctx, g))
		return g.Document.ID
	}
	save := func(ext, title, text string) model.ID { return saveIn(js[0], ext, title, text) }
	picked := save("1", "Open a shelter", "A new shelter downtown.")
	save("2", "Pay a claim", "The claim mentions a shelter.") // there, but left unticked
	issue, err := st.CreateIssueFromSearch(ctx, "Shelters", []model.ID{picked}, &store.IssueSearch{Query: "shelter", JurisdictionID: js[0].ID})
	must(err)

	// suggested maps the open suggestions' numbers to their evidence.
	suggested := func() map[string]string {
		t.Helper()
		v, err := st.IssueBySlug(ctx, "shelters")
		must(err)
		out := map[string]string{}
		for _, m := range v.Members {
			if m.Status == store.IssueSuggested {
				out[m.Number] = m.Evidence
			}
		}
		return out
	}
	run := func() {
		t.Helper()
		_, err := Suggest(ctx, st)
		must(err)
	}
	run()
	if s := suggested(); len(s) != 0 {
		t.Fatalf("documents from before the search was saved: %v", s)
	}

	// New documents: a match, a miss, and a match in the other council.
	three := save("3", "Fund winter beds", "Money for\n\nthe shelter on Foster.")
	four := save("4", "Sheltering in place rules", "")
	save("5", "Rename a street", "")
	saveIn(js[1], "6", "Regional shelter plan", "")
	run()
	s := suggested()
	if len(s) != 2 || !strings.Contains(s["3"], "Matches the search “shelter”\n") || strings.Count(s["3"], "\n") != 1 || !strings.Contains(s["3"], store.SnippetOpen+"shelter"+store.SnippetClose) || s["4"] == "" {
		t.Fatalf("suggested = %q", s)
	}
	// Reparsing a document keeps it in place, so an old one isn't new again.
	save("2", "Pay a claim", "The claim mentions a shelter twice: shelter.")
	// A decision sticks across runs.
	must(st.SetIssueMember(ctx, issue, three, store.IssueRejected))
	must(st.SetIssueMember(ctx, issue, four, store.IssueApproved))
	run()
	if s := suggested(); len(s) != 0 {
		t.Errorf("suggested after deciding = %v", s)
	}

	// Editing the words applies at once, from the same starting point.
	qs, err := st.IssueSearches(ctx, issue)
	must(err)
	if len(qs) != 1 {
		t.Fatalf("searches = %+v", qs)
	}
	must(st.EditIssueSearch(ctx, issue, qs[0].ID, "street OR claim"))
	must(SuggestFromSearches(ctx, st, issue))
	if s := suggested(); len(s) != 1 || s["5"] == "" {
		t.Errorf("suggested after editing = %v", s)
	}
	if err := st.EditIssueSearch(ctx, issue, qs[0].ID, " - "); err == nil {
		t.Error("a search without words was accepted")
	}

	// Merging keeps open suggestions open and moves the search along.
	into, err := st.CreateIssue(ctx, "Everything", nil)
	must(err)
	must(st.MergeIssues(ctx, into, issue))
	v, err := st.IssueBySlug(ctx, "everything")
	must(err)
	status := map[string]string{}
	for _, m := range v.Members {
		status[m.Number] = m.Status
	}
	if status["1"] != store.IssueApproved || status["5"] != store.IssueSuggested {
		t.Errorf("members after merge = %v", status)
	}

	// Turning the search off withdraws what it suggested.
	must(st.DeleteIssueSearch(ctx, into, qs[0].ID))
	v, err = st.IssueBySlug(ctx, "everything")
	must(err)
	for _, m := range v.Members {
		if m.Status == store.IssueSuggested {
			t.Errorf("still suggested after turning off: %s", m.Number)
		}
	}
}

func TestAddSearchSuggestions(t *testing.T) {
	links := []store.MemberSuggestion{{IssueID: 1, DocumentID: 7, Evidence: "linked"}}
	got := addSearchSuggestions(links, []store.MemberSuggestion{{IssueID: 1, DocumentID: 7, Evidence: "matched", SearchID: 3}, {IssueID: 1, DocumentID: 8, SearchID: 3}})
	if len(got) != 2 || got[0].Evidence != "linked\nmatched" || got[0].SearchID != 0 || got[1].SearchID != 3 {
		t.Errorf("joined = %+v", got)
	}
}
