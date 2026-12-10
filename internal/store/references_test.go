package store

import (
	"context"
	"testing"

	"github.com/mpKness/civic/internal/model"
)

func TestResolveReferences(t *testing.T) {
	ctx := context.Background()
	s := openTest(t)
	f := setup(t, s)

	target := sampleGraph(f) // 2026-1, ordinance 190001
	must(t, s.SaveDocument(ctx, target))

	citing := &model.DocumentGraph{
		Document: model.Document{JurisdictionID: f.j.ID, AdapterID: "test", ExternalID: "2026-2", Title: "Follow-up", SourceRecordID: f.rec.ID},
		References: []model.Reference{
			{Kind: "ordinance", Value: "190001", Context: "This builds on Ordinance 190001."},
			{Kind: "resolution", Value: "37700", Context: "Resolution 37700 directed staff."},
			{Kind: "ordinance", Value: "171301", Context: "In 1997, Ordinance 171301 set fees."},
			{Kind: "code", Value: "chapter 17.20", Context: "Amend Chapter 17.20."},
		},
	}
	must(t, s.SaveDocument(ctx, citing))
	must(t, s.UpsertCatalog(ctx, []model.CatalogEntry{{AdapterID: "test", URL: "https://example.test/resolution/37700",
		Number: "37700", DocType: "resolution", Title: "Direct staff", SourceRecordID: f.rec.ID}}))

	refs, err := s.ResolveReferences(ctx, citing.Document.ID)
	must(t, err)
	if len(refs) != 4 {
		t.Fatalf("refs = %d", len(refs))
	}
	if r := refs[0]; r.Target != target.Document.ID || r.TargetExternalID != "2026-1" || r.CitedBy != 1 {
		t.Errorf("stored target: %+v", r)
	}
	if r := refs[1]; r.Target != 0 || r.Listed == nil || r.Listed.Number != "37700" || !r.Resolved() {
		t.Errorf("listed target: %+v", r)
	}
	if r := refs[2]; r.Resolved() {
		t.Errorf("old ordinance should be unmatched: %+v", r)
	}
	if r := refs[3]; r.Resolved() || r.Kind != "code" {
		t.Errorf("code reference resolved to a document: %+v", r)
	}

	cites, err := s.CitationsOf(ctx, target.Document.ID)
	must(t, err)
	if len(cites) != 1 || cites[0].ExternalID != "2026-2" || cites[0].Reference.Value != "190001" {
		t.Errorf("citations = %+v", cites)
	}

	// Saving again replaces references rather than adding to them.
	citing.References = citing.References[:1]
	must(t, s.SaveDocument(ctx, citing))
	g, err := s.LoadDocument(ctx, citing.Document.ID)
	must(t, err)
	if len(g.References) != 1 || g.References[0].Context != "This builds on Ordinance 190001." {
		t.Errorf("reloaded references = %+v", g.References)
	}
}
