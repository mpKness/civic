package store

import (
	"context"
	"strings"
	"testing"

	"github.com/mpKness/civic/internal/model"
)

func TestFTSQuery(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"", ""},
		{"   ", ""},
		{"_ % !", ""},
		{"parks ", `"parks"`},
		{"parks sidewalk ", `"parks" AND "sidewalk"`},
		{"park", `"park"`},
		{"ab", `"ab"`},
		{`"bull run" water`, `"bull run" AND "water"`},
		{`"bull run`, `"bull run"`},
		{"2026-312", `"2026 312"`},
		{"housing OR shelter ", `("housing" OR "shelter")`},
		{"OR housing ", `"housing"`},
		{"housing -camping ", `("housing") NOT "camping"`},
		{"-camping", ""},
		{`NEAR( x"y`, `"NEAR" AND "x y"`},
	} {
		if got := ftsQuery(c.in); got != c.want {
			t.Errorf("ftsQuery(%q) = %s, want %s", c.in, got, c.want)
		}
	}
}

// searchFixture saves three documents: one about parks in the page text
// only, one with parks in its title, and one about sewers.
func searchFixture(t *testing.T) (*Store, fixture, map[string]model.ID) {
	t.Helper()
	ctx := context.Background()
	s := openTest(t)
	f := setup(t, s)
	ids := map[string]model.ID{}
	save := func(num, title, text string, refs ...string) {
		g := sampleGraph(f)
		g.Document.ExternalID, g.Document.Title = num, title
		g.Identifiers = []model.DocumentIdentifier{{Scheme: "document_number", Value: num}}
		g.Text = text
		for _, r := range refs {
			g.References = append(g.References, model.Reference{Kind: "ordinance", Value: r, SourceRecordID: f.rec.ID})
		}
		must(t, s.SaveDocument(ctx, g))
		ids[num] = g.Document.ID
	}
	save("2026-10", "Approve a contract", "Money for new benches in Laurelhurst Park and nearby parking.")
	save("2026-11", "Rename two parks", "This renames parks.", "2026-12")
	save("2026-12", "Fix sewer lines", "Replaces old pipes under SE Division Street.")
	save("2026-13", "Unrelated budget item", "Nothing to see.")
	return s, f, ids
}

func TestFullTextSearch(t *testing.T) {
	ctx := context.Background()
	s, _, _ := searchFixture(t)
	search := func(q, sort string) []DocumentSummary {
		t.Helper()
		docs, _, err := s.ListDocuments(ctx, DocumentFilter{Query: q, Sort: sort})
		must(t, err)
		return docs
	}
	nums := func(docs []DocumentSummary) string {
		var out []string
		for _, d := range docs {
			out = append(out, d.ExternalID)
		}
		return strings.Join(out, " ")
	}
	// Stemming finds park/parks/parking; the title match ranks first.
	if got := nums(search("parks ", SortRelevance)); got != "2026-11 2026-10" {
		t.Errorf("parks by relevance: %s", got)
	}
	if got := nums(search("Division", "")); got != "2026-12" {
		t.Errorf("body text: %s", got)
	}
	if got := nums(search(`"Division Street"`, "")); got != "2026-12" {
		t.Errorf("phrase: %s", got)
	}
	if got := nums(search(`"Street Division"`, "")); got != "" {
		t.Errorf("phrase out of order: %s", got)
	}
	if got := nums(search("parks -benches ", "")); got != "2026-11" {
		t.Errorf("exclude: %s", got)
	}
	if got := nums(search("sewer OR benches ", SortRelevance)); !strings.Contains(got, "2026-10") || !strings.Contains(got, "2026-12") {
		t.Errorf("or: %s", got)
	}
	// Part of a word finds titles (LIKE), not page text.
	if got := nums(search("Renam", "")); got != "2026-11" {
		t.Errorf("title part: %s", got)
	}
	if got := nums(search("Laurel", "")); got != "" {
		t.Errorf("body part: %s", got)
	}
	// Numbers still match exactly and come first.
	if got := nums(search("2026-12", SortRelevance)); !strings.HasPrefix(got, "2026-12") {
		t.Errorf("number: %s", got)
	}
	d := search("benches", "")
	if len(d) != 1 || !strings.Contains(d[0].Snippet, SnippetOpen+"benches"+SnippetClose) {
		t.Errorf("snippet: %+v", d)
	}
	// A title-only match has no snippet.
	for _, d := range search("Approve", "") {
		if d.Snippet != "" {
			t.Errorf("title match snippet %q", d.Snippet)
		}
	}
}

func TestSearchReindexesOnSave(t *testing.T) {
	ctx := context.Background()
	s, f, _ := searchFixture(t)
	g := sampleGraph(f)
	g.Document.ExternalID, g.Document.Title = "2026-12", "Fix sewer lines"
	g.Text = "Now about storm drains."
	must(t, s.SaveDocument(ctx, g))
	for q, want := range map[string]int{"Division": 0, "drains": 1} {
		docs, _, err := s.ListDocuments(ctx, DocumentFilter{Query: q})
		must(t, err)
		if len(docs) != want {
			t.Errorf("%s: %d docs, want %d", q, len(docs), want)
		}
	}
}

func TestSearchRelated(t *testing.T) {
	ctx := context.Background()
	s, _, ids := searchFixture(t)
	// "Rename two parks" cites 2026-12 in its text. Link the contract to
	// the budget item and put the sewer and budget items in an Issue.
	_, err := s.AddLink(ctx, ids["2026-10"], ids["2026-13"], "amends", "", "test")
	must(t, err)

	rel, hits, err := s.SearchRelated(ctx, DocumentFilter{Query: "parks "}, 10)
	must(t, err)
	got := map[string][]string{}
	for _, r := range rel {
		got[r.ExternalID] = r.Reasons
	}
	if len(rel) != 2 || got["2026-12"][0] != "Cited by 2026-11" || got["2026-13"][0] != "Amended by 2026-10" {
		t.Errorf("related: %+v", got)
	}
	if len(hits) != 0 {
		t.Errorf("issues: %+v", hits)
	}

	_, err = s.CreateIssue(ctx, "Sewers and money", []model.ID{ids["2026-12"], ids["2026-13"]})
	must(t, err)
	rel, hits, err = s.SearchRelated(ctx, DocumentFilter{Query: "sewer"}, 10)
	must(t, err)
	if len(hits) != 1 || hits[0].Title != "Sewers and money" || hits[0].Matches != 1 || hits[0].Members != 2 {
		t.Errorf("issue hits: %+v", hits)
	}
	got = map[string][]string{}
	for _, r := range rel {
		got[r.ExternalID] = r.Reasons
	}
	if len(got["2026-13"]) == 0 || got["2026-13"][0] != "In the Issue “Sewers and money”" {
		t.Errorf("issue member: %+v", got)
	}
	if len(got["2026-11"]) == 0 || got["2026-11"][0] != "Cites 2026-12" {
		t.Errorf("citing document: %+v", got)
	}

	// Another government's documents stay out of a scoped search.
	rel, _, err = s.SearchRelated(ctx, DocumentFilter{Query: "sewer", JurisdictionID: 9999}, 10)
	must(t, err)
	if len(rel) != 0 {
		t.Errorf("scoped: %+v", rel)
	}
}
