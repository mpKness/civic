package store

import (
	"context"
	"testing"
	"time"

	"github.com/mpKness/civic/internal/model"
)

func TestStats(t *testing.T) {
	ctx := context.Background()
	s := openTest(t)
	f := setup(t, s)
	g := sampleGraph(f)
	must(t, s.SaveDocument(ctx, g))
	must(t, s.ReplaceTestimony(ctx, g.Document.ID, f.rec.URL, []model.Testimony{
		{SubmitterName: "A Person", SourceRecordID: f.rec.ID},
		{SubmitterName: "B Org", Organization: "B Org", SubmitterKind: model.SubmitterOrganization, SourceRecordID: f.rec.ID},
	}))
	// The same PDF fetched twice is stored once.
	for i := 0; i < 2; i++ {
		pdf := model.SourceRecord{URL: "https://example.test/a.pdf", FetchedAt: time.Date(2026, 12, 2, i, 0, 0, 0, time.UTC),
			HTTPStatus: 200, ContentType: "application/pdf", SHA256: "pdf1", Size: 1000, AdapterID: "test"}
		must(t, s.InsertSourceRecord(ctx, &pdf))
	}

	st, err := s.Stats(ctx)
	must(t, err)
	if st.Counts["documents"] != 1 || st.Counts["votes"] != 3 || st.Counts["testimony"] != 2 || st.Counts["pages"] != 3 {
		t.Errorf("counts = %v", st.Counts)
	}
	if st.Testimony[""] != 1 || st.Testimony["organization"] != 1 {
		t.Errorf("testimony = %v", st.Testimony)
	}
	if len(st.UnmatchedVoters) != 1 || st.UnmatchedVoters[0] != (NameCount{"Smith", 1}) {
		t.Errorf("unmatched = %v", st.UnmatchedVoters)
	}
	if st.Raw["pages"] != (BlobUsage{1, 3}) || st.Raw["files"] != (BlobUsage{1, 1000}) {
		t.Errorf("raw = %v", st.Raw)
	}
	if st.Database.Bytes <= 0 || st.Migration == "" {
		t.Errorf("database = %+v, migration %q", st.Database, st.Migration)
	}
	for _, k := range []string{"links", "issues", "issueDocuments"} {
		if n, ok := st.Pending[k]; !ok || n != 0 {
			t.Errorf("pending[%s] = %d, %v", k, n, ok)
		}
	}
	must(t, s.Ping(ctx))
}
