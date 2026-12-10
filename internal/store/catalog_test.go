package store

import (
	"context"
	"testing"
	"time"

	"github.com/mpKness/civic/internal/model"
)

func TestCatalogUpsertAndLookup(t *testing.T) {
	ctx := context.Background()
	s := openTest(t)
	older := model.SourceRecord{URL: "https://example.org/past", FetchedAt: time.Now(), HTTPStatus: 200, SHA256: "aa", AdapterID: "a"}
	newer := older
	newer.SHA256 = "bb"
	must(t, s.InsertSourceRecord(ctx, &older))
	must(t, s.InsertSourceRecord(ctx, &newer))

	pending := model.CatalogEntry{AdapterID: "a", URL: "https://example.org/ordinance/fuel", ExternalID: "2026-312",
		DocType: "ordinance", Title: "Fuel storage", Disposition: "", ListedDate: model.Date{Year: 2026, Month: 9, Day: 24}, SourceRecordID: older.ID}
	passed := pending
	passed.URL, passed.Number, passed.Disposition, passed.SourceRecordID = "https://example.org/ordinance/passed/192251", "192251", "Passed", newer.ID
	passed.ListedDate = model.Date{Year: 2026, Month: 11, Day: 12}
	noNumber := model.CatalogEntry{AdapterID: "a", URL: "https://example.org/report/x", Title: "X", SourceRecordID: older.ID}

	must(t, s.UpsertCatalog(ctx, []model.CatalogEntry{pending, noNumber}))
	must(t, s.UpsertCatalog(ctx, []model.CatalogEntry{passed}))
	// Reparsing the older listing must not roll the row back.
	must(t, s.UpsertCatalog(ctx, []model.CatalogEntry{pending}))

	for _, key := range []string{"2026-312", "192251"} {
		m, err := s.LookupCatalog(ctx, key)
		must(t, err)
		if len(m) != 1 {
			t.Fatalf("%s: %d matches, want 1 (one row per document)", key, len(m))
		}
		if e := m[0].Entry; e.URL != passed.URL || e.Number != "192251" || e.Disposition != "Passed" || e.ListedDate != passed.ListedDate {
			t.Errorf("%s: %+v", key, e)
		}
		if m[0].DocumentID != 0 {
			t.Errorf("%s: unfetched document has id %d", key, m[0].DocumentID)
		}
	}
	m, err := s.LookupCatalog(ctx, "999999")
	must(t, err)
	if len(m) != 0 {
		t.Errorf("unknown number matched %v", m)
	}

	sum, err := s.CatalogSummary(ctx)
	must(t, err)
	if sum.Entries != 2 || sum.Fetched != 0 || sum.Latest != passed.ListedDate {
		t.Errorf("summary = %+v", sum)
	}
}
