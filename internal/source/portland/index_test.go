package portland

import (
	"os"
	"testing"

	"github.com/mpKness/civic/internal/model"
	"github.com/mpKness/civic/internal/source"
)

func readFixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestParsePastIndex(t *testing.T) {
	entries, next, err := ParseIndexEntries(readFixture(t, "documents-past-page0.html"), PastIndexURL)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 25 {
		t.Fatalf("entries = %d, want 25", len(entries))
	}
	first := entries[0]
	if first.URL != "https://www.portland.gov/council/documents/ordinance/passed/192259" || first.DocumentNumber != "2026-401" ||
		first.DocType != "ordinance" || first.Disposition != "Passed" || first.Date.String() != "2026-12-02" {
		t.Errorf("first = %+v", first)
	}
	if next != PastIndexURL+"?page=1" {
		t.Errorf("next = %q", next)
	}
	// Newest first.
	for i := 1; i < len(entries); i++ {
		if entries[i-1].Date.Before(entries[i].Date) {
			t.Errorf("not sorted at %d: %s before %s", i, entries[i-1].Date, entries[i].Date)
		}
	}
}

func TestParseUpcomingIndex(t *testing.T) {
	entries, _, err := ParseIndexEntries(readFixture(t, "documents-upcoming.html"), UpcomingIndexURL)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 25 {
		t.Fatalf("entries = %d", len(entries))
	}
	e := entries[0]
	if e.DocumentNumber != "2026-398" || e.DocType != "report" || e.Date.String() != "2026-12-02" ||
		e.URL != "https://www.portland.gov/council/documents/report/noise-review-board-appointment" {
		t.Errorf("first = %+v", e)
	}
}

func TestIndexWindow(t *testing.T) {
	body := readFixture(t, "documents-past-page0.html")
	rec := model.SourceRecord{URL: PastIndexURL}
	count := func(res *source.Result) (follow, all int, nextFollow bool) {
		for _, l := range res.Links {
			if l.Kind == source.KindDocument {
				all++
				if l.Follow {
					follow++
				}
			}
			if l.Kind == source.KindDocumentIndex {
				nextFollow = l.Follow
			}
		}
		return
	}
	// Since Dec 1: 11 documents dated Dec 1-2; page 2 not needed.
	res, err := ParseIndex(rec, body, source.DiscoverQuery{Since: model.Date{Year: 2026, Month: 12, Day: 1}})
	if err != nil {
		t.Fatal(err)
	}
	if f, a, n := count(res); f != 11 || a != 25 || n {
		t.Errorf("since Dec 1: follow %d of %d, next %v", f, a, n)
	}
	// Since Nov 1: everything on the page, and keep paging.
	res, _ = ParseIndex(rec, body, source.DiscoverQuery{Since: model.Date{Year: 2026, Month: 11, Day: 1}})
	if f, _, n := count(res); f != 25 || !n {
		t.Errorf("since Nov 1: follow %d, next %v", f, n)
	}
	// Until Nov 18: Nov 18 (4), Nov 17 (1), Nov 12 (8), and keep paging.
	res, _ = ParseIndex(rec, body, source.DiscoverQuery{Since: model.Date{Year: 2026, Month: 1, Day: 1}, Until: model.Date{Year: 2026, Month: 11, Day: 18}})
	if f, _, n := count(res); f != 13 || !n {
		t.Errorf("until Nov 18: follow %d, next %v", f, n)
	}
}

func TestIndexCatalog(t *testing.T) {
	rec := model.SourceRecord{ID: 7, URL: PastIndexURL}
	res, err := ParseIndex(rec, readFixture(t, "documents-past-page0.html"), source.DiscoverQuery{})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Catalog) != 25 {
		t.Fatalf("catalog = %d rows, want 25", len(res.Catalog))
	}
	c := res.Catalog[0]
	if c.ExternalID != "2026-401" || c.Number != "192259" || c.DocType != "ordinance" || c.Disposition != "Passed" ||
		c.ListedDate.String() != "2026-12-02" || c.SourceRecordID != 7 || c.AdapterID != AdapterID || c.Title == "" || c.Title == "192259" {
		t.Errorf("first = %+v", c)
	}
	// A document without a final number keeps Number empty.
	up, err := ParseIndex(model.SourceRecord{URL: UpcomingIndexURL}, readFixture(t, "documents-upcoming.html"), source.DiscoverQuery{})
	if err != nil {
		t.Fatal(err)
	}
	if n := up.Catalog[0]; n.ExternalID != "2026-398" || n.Number != "" {
		t.Errorf("upcoming first = %+v", n)
	}
}
