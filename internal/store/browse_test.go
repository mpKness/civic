package store

import (
	"context"
	"testing"

	"github.com/mpKness/civic/internal/model"
)

func TestListDocuments(t *testing.T) {
	ctx := context.Background()
	s := openTest(t)
	f := setup(t, s)
	a := sampleGraph(f) // 2026-1, passed, last activity 2026-11-12
	must(t, s.SaveDocument(ctx, a))
	b := sampleGraph(f)
	b.Document.ExternalID, b.Document.Title, b.Document.DocType = "2026-2", "Rename 100% of parks", "resolution"
	b.Document.Status, b.Document.StatusRaw = model.StatusPending, ""
	b.Identifiers = []model.DocumentIdentifier{{Scheme: "document_number", Value: "2026-2"}}
	b.Events[0].Event.OccurredOn = model.Date{Year: 2026, Month: 12, Day: 3}
	must(t, s.SaveDocument(ctx, b))

	numbers := func(f DocumentFilter) []string {
		t.Helper()
		docs, _, err := s.ListDocuments(ctx, f)
		must(t, err)
		var out []string
		for _, d := range docs {
			out = append(out, d.ExternalID)
		}
		return out
	}
	eq := func(name string, got []string, want ...string) {
		t.Helper()
		if len(got) != len(want) {
			t.Errorf("%s: got %v, want %v", name, got, want)
			return
		}
		for i := range got {
			if got[i] != want[i] {
				t.Errorf("%s: got %v, want %v", name, got, want)
				return
			}
		}
	}
	eq("all, newest activity first", numbers(DocumentFilter{}), "2026-2", "2026-1")
	eq("title search", numbers(DocumentFilter{Query: "thing"}), "2026-1")
	eq("ordinance number", numbers(DocumentFilter{Query: "190001"}), "2026-1")
	eq("percent is literal", numbers(DocumentFilter{Query: "100%"}), "2026-2")
	eq("underscore is literal", numbers(DocumentFilter{Query: "_"}))
	eq("status", numbers(DocumentFilter{Status: "passed"}), "2026-1")
	eq("type", numbers(DocumentFilter{DocType: "resolution"}), "2026-2")
	eq("since", numbers(DocumentFilter{Since: model.Date{Year: 2026, Month: 12, Day: 1}}), "2026-2")
	eq("until", numbers(DocumentFilter{Until: model.Date{Year: 2026, Month: 11, Day: 30}}), "2026-1")

	docs, more, err := s.ListDocuments(ctx, DocumentFilter{Limit: 1})
	must(t, err)
	if len(docs) != 1 || !more {
		t.Errorf("limit 1: %d docs, more=%v", len(docs), more)
	}
	if docs[0].LastActivity.String() != "2026-12-03" || docs[0].Events != 1 {
		t.Errorf("summary = %+v", docs[0])
	}
	docs, more, err = s.ListDocuments(ctx, DocumentFilter{Limit: 1, Offset: 1})
	must(t, err)
	if len(docs) != 1 || more || docs[0].ExternalID != "2026-1" {
		t.Errorf("page 2 = %+v more=%v", docs, more)
	}

	st, types, err := s.DocumentFacets(ctx, 0)
	must(t, err)
	if len(st) != 2 || len(types) != 2 {
		t.Errorf("facets = %v %v", st, types)
	}
}
