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

func doc(id model.ID, title, dept, sponsor string, meetings []model.ID, refs ...string) store.DocFeatures {
	d := store.DocFeatures{ID: id, ExternalID: "2026-" + string(rune('0'+id)), Title: title, Department: dept, Sponsor: sponsor, Meetings: meetings}
	for _, r := range refs {
		k, v, _ := strings.Cut(r, ":")
		d.References = append(d.References, model.Reference{DocumentID: id, Kind: k, Value: v})
	}
	return d
}

func TestRelatedPairs(t *testing.T) {
	docs := []store.DocFeatures{
		// Companion ordinances: never cite each other.
		doc(1, "Adopt the Critical Energy Infrastructure Hub Policy Project to reduce natural hazards risk (amend Code Titles 33 and 24)", "Planning", "Mayor", []model.ID{10, 11, 12}, "code:title 33"),
		doc(2, "Add Bulk Fuel Terminal Capacity Reduction Regulations Code to reduce Critical Energy Infrastructure Hub fuel storage", "Planning", "Mayor", []model.ID{10, 11, 12}, "code:chapter 17.112"),
		// Same agenda, same bureau and sponsor, different topic.
		doc(3, "Amend the Zoning Code to facilitate housing production in the Central City", "Planning", "Mayor", []model.ID{10, 11}, "code:title 33"),
		// A recurring agenda item.
		doc(4, "Committee Chair updates", "", "Councilor A", []model.ID{20}),
		doc(5, "Committee Chair updates", "", "Councilor A", []model.ID{21}),
		doc(6, "Committee Chair updates", "", "Councilor A", []model.ID{22}),
		// Share a real citation.
		doc(7, "Extend the transportation fee program", "Transportation", "Councilor B", nil, "ordinance:192171"),
		doc(8, "Adjust income-qualified discounts", "Transportation", "Councilor B", nil, "ordinance:192171"),
	}
	pairs := RelatedPairs(docs, Boilerplate(docs))
	got := map[[2]model.ID]Pair{}
	for _, p := range pairs {
		got[[2]model.ID{p.A, p.B}] = p
	}
	p, ok := got[[2]model.ID{1, 2}]
	if !ok {
		t.Fatalf("companions 1 and 2 not suggested: %+v", pairs)
	}
	for _, want := range []string{"title words in common: ", "heard at 3 of the same meetings", "same bureau", "same sponsor"} {
		if !strings.Contains(p.Evidence, want) {
			t.Errorf("evidence %q lacks %q", p.Evidence, want)
		}
	}
	if _, ok := got[[2]model.ID{7, 8}]; !ok {
		t.Errorf("shared citation not suggested: %+v", pairs)
	}
	for _, bad := range [][2]model.ID{{1, 3}, {2, 3}, {4, 5}, {4, 6}, {5, 6}} {
		if q, ok := got[bad]; ok {
			t.Errorf("unexpected pair %v: %+v", bad, q)
		}
	}
}

func TestBoilerplate(t *testing.T) {
	var docs []store.DocFeatures
	for i := 0; i < 12; i++ {
		docs = append(docs, doc(model.ID(i+1), "x", "", "", nil, "resolution:37664"))
	}
	docs[0].References = append(docs[0].References, model.Reference{Kind: "ordinance", Value: "192171"})
	b := Boilerplate(docs)
	if !b["resolution 37664"] || b["ordinance 192171"] {
		t.Errorf("boilerplate = %v", b)
	}
}

func TestSuggestSyncsCitations(t *testing.T) {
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
	rec := model.SourceRecord{URL: "https://example.test/1", FetchedAt: time.Now(), HTTPStatus: 200, SHA256: "a", AdapterID: "test"}
	must(st.InsertSourceRecord(ctx, &rec))
	save := func(ext, title string, ids []model.DocumentIdentifier, refs ...model.Reference) model.ID {
		g := &model.DocumentGraph{Document: model.Document{JurisdictionID: j.ID, AdapterID: "test", ExternalID: ext, Title: title, SourceRecordID: rec.ID},
			Identifiers: append([]model.DocumentIdentifier{{Scheme: "document_number", Value: ext}}, ids...), References: refs}
		must(st.SaveDocument(ctx, g))
		return g.Document.ID
	}
	old := save("2026-1", "Establish a fee", []model.DocumentIdentifier{{Scheme: "ordinance_number", Value: "190001"}})
	citing := save("2026-2", "Change the fee", nil,
		model.Reference{Kind: "ordinance", Value: "190001", Context: "Ordinance 190001 set the fee."},
		model.Reference{Kind: "resolution", Value: "37700", Context: "Resolution 37700 asked for it."},
		model.Reference{Kind: "ordinance", Value: "171301", Context: "Ordinance 171301, from 1997."})
	must(st.UpsertCatalog(ctx, []model.CatalogEntry{{AdapterID: "test", URL: "https://example.test/r/37700", ExternalID: "2025-9", Number: "37700", SourceRecordID: rec.ID}}))

	res, err := Suggest(ctx, st)
	must(err)
	if res.Cites != 2 || res.Added != 2 {
		t.Fatalf("result = %+v (the unmatched 171301 must not become a link)", res)
	}
	ls, err := st.Links(ctx, store.LinkFilter{Status: store.LinkSuggested})
	must(err)
	var toOld, toListed *store.LinkView
	for i := range ls {
		switch {
		case ls[i].To == old:
			toOld = &ls[i]
		case !ls[i].Stored:
			toListed = &ls[i]
		}
	}
	if toOld == nil || toOld.From != citing || toOld.Kind != "cites" || toOld.Evidence != "Ordinance 190001 set the fee." {
		t.Errorf("stored target link = %+v", toOld)
	}
	if toListed == nil || toListed.ToNumber != "2025-9" || toListed.ToURL != "https://example.test/r/37700" {
		t.Fatalf("listed target link = %+v", toListed)
	}

	// A rejected suggestion is never suggested again.
	must(st.DecideLink(ctx, toOld.ID, store.LinkRejected, "", "test"))
	// Once the listed document is stored, its link moves onto it.
	stored := save("2025-9", "Ask for a fee", []model.DocumentIdentifier{{Scheme: "resolution_number", Value: "37700"}})
	res, err = Suggest(ctx, st)
	must(err)
	if res.Added != 0 {
		t.Errorf("second run added %d", res.Added)
	}
	ls, err = st.Links(ctx, store.LinkFilter{})
	must(err)
	if len(ls) != 2 {
		t.Fatalf("links = %+v", ls)
	}
	for _, l := range ls {
		switch l.ID {
		case toOld.ID:
			if l.Status != store.LinkRejected {
				t.Errorf("rejected link came back as %s", l.Status)
			}
		case toListed.ID:
			if l.To != stored || !l.Stored || l.ToNumber != "2025-9" {
				t.Errorf("link not moved to stored document: %+v", l)
			}
		default:
			t.Errorf("unexpected link %+v", l)
		}
	}

	// Approve with a type; a later run keeps the decision.
	must(st.DecideLink(ctx, toListed.ID, store.LinkApproved, "amends", "test"))
	_, err = Suggest(ctx, st)
	must(err)
	ls, err = st.Links(ctx, store.LinkFilter{ID: toListed.ID})
	must(err)
	if ls[0].Status != store.LinkApproved || ls[0].Kind != "amends" || ls[0].DecidedBy != "test" {
		t.Errorf("approved link = %+v", ls[0])
	}
	if err := st.DecideLink(ctx, toListed.ID, store.LinkApproved, "bogus", "test"); err != store.ErrBadLink {
		t.Errorf("bad kind: %v", err)
	}
}
