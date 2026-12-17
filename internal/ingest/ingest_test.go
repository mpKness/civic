package ingest

import (
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mpKness/civic/internal/fetch"
	"github.com/mpKness/civic/internal/model"
	"github.com/mpKness/civic/internal/rawstore"
	"github.com/mpKness/civic/internal/source"
	"github.com/mpKness/civic/internal/source/portland"
	"github.com/mpKness/civic/internal/store"
)

const testdata = "../source/portland/testdata/"

// fixtureTransport serves saved pages instead of the network.
type fixtureTransport struct {
	mu     sync.Mutex
	files  map[string]string // URL -> fixture file
	hits   map[string]int
	accept map[string]string // URL -> Accept header sent
	agent  map[string]string // URL -> User-Agent sent
}

func (f *fixtureTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	f.mu.Lock()
	f.hits[r.URL.String()]++
	if f.accept != nil {
		f.accept[r.URL.String()] = r.Header.Get("Accept")
	}
	if f.agent != nil {
		f.agent[r.URL.String()] = r.Header.Get("User-Agent")
	}
	name, ok := f.files[r.URL.String()]
	f.mu.Unlock()
	resp := &http.Response{Request: r, Header: http.Header{"Content-Type": {"text/html"}}, StatusCode: 404, Body: io.NopCloser(strings.NewReader("not found"))}
	if r.URL.Path == "/robots.txt" {
		resp.StatusCode, resp.Body = 200, io.NopCloser(strings.NewReader("User-agent: *\nDisallow: /search/\n"))
		return resp, nil
	}
	if ok {
		b, err := os.ReadFile(testdata + name)
		if err != nil {
			return nil, err
		}
		resp.StatusCode, resp.Body = 200, io.NopCloser(strings.NewReader(string(b)))
	}
	return resp, nil
}

func newTestIngester(t *testing.T, files map[string]string) (*Ingester, *fixtureTransport) {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "civic.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	raw, err := rawstore.New(filepath.Join(dir, "raw"))
	if err != nil {
		t.Fatal(err)
	}
	tr := &fixtureTransport{files: files, hits: map[string]int{}}
	f := fetch.New(st, raw, fetch.Options{
		HTTPClient: &http.Client{Transport: tr},
		Sleep:      func(context.Context, time.Duration) error { return nil },
	})
	return New(st, raw, f, source.NewRegistry(portland.New()), nil), tr
}

const docURL = "https://www.portland.gov/council/documents/ordinance/title-17-bulk-fuel-terminal-capacity-reduction-regulations"

func TestFetchDocumentResolvesPeople(t *testing.T) {
	ctx := context.Background()
	in, _ := newTestIngester(t, map[string]string{docURL: "document-2026-312.html"})
	out, err := in.FetchURL(ctx, docURL, false, source.DiscoverQuery{})
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Documents) != 1 {
		t.Fatalf("documents = %v", out.Documents)
	}
	if len(out.Unresolved) != 0 {
		t.Errorf("unresolved names: %v", out.Unresolved)
	}

	ids, err := in.Store.FindDocuments(ctx, "192251")
	if err != nil || len(ids) != 1 {
		t.Fatalf("find by ordinance number: %v %v", ids, err)
	}
	g, err := in.Store.LoadDocument(ctx, ids[0])
	if err != nil {
		t.Fatal(err)
	}
	if g.Document.IntroducedByPersonID == 0 {
		t.Error("introduced-by not resolved to the mayor")
	}
	green, err := in.Store.PersonByID(ctx, g.Events[1].Motions[0].MoverPersonID)
	if err != nil || green.DisplayName != "Mitch Green" {
		t.Errorf("mover = %+v %v", green, err)
	}
	var votes, resolved int
	for _, e := range g.Events {
		if e.Event.BodyID == 0 || e.Meeting == nil || e.Meeting.BodyID != e.Event.BodyID {
			t.Errorf("event %d body/meeting not linked", e.Event.Seq)
		}
		for _, rc := range e.RollCalls {
			for _, v := range rc.Votes {
				votes++
				if v.PersonID != 0 {
					resolved++
				}
				if v.SourceRecordID != out.Record.ID {
					t.Errorf("vote provenance %d, want %d", v.SourceRecordID, out.Record.ID)
				}
			}
		}
	}
	if votes != 72 || resolved != votes {
		t.Errorf("votes %d resolved %d, want 72/72", votes, resolved)
	}

	// The parse was recorded.
	var runs int
	in.Store.DB().QueryRow(`SELECT count(*) FROM parse_run WHERE error = ''`).Scan(&runs)
	if runs != 1 {
		t.Errorf("parse runs = %d", runs)
	}
}

func TestReparseIsIdempotent(t *testing.T) {
	ctx := context.Background()
	in, tr := newTestIngester(t, map[string]string{docURL: "document-2026-312.html"})
	if _, err := in.FetchURL(ctx, docURL, false, source.DiscoverQuery{}); err != nil {
		t.Fatal(err)
	}
	count := func(table string) int {
		var n int
		in.Store.DB().QueryRow(`SELECT count(*) FROM ` + table).Scan(&n)
		return n
	}
	before := []int{count("document"), count("document_event"), count("motion"), count("roll_call"), count("vote"), count("meeting"), count("person")}
	hits := tr.hits[docURL]

	// A fresh ingester (new process) re-parses from the store only.
	in2 := New(in.Store, in.Raw, in.Fetcher, in.Registry, nil)
	stats, err := in2.Reparse(ctx, "")
	if err != nil || len(stats.Errors) != 0 || stats.Documents != 1 {
		t.Fatalf("reparse: %+v %v", stats, err)
	}
	after := []int{count("document"), count("document_event"), count("motion"), count("roll_call"), count("vote"), count("meeting"), count("person")}
	for i := range before {
		if before[i] != after[i] {
			t.Errorf("counts changed: %v -> %v", before, after)
			break
		}
	}
	if tr.hits[docURL] != hits {
		t.Error("reparse used the network")
	}
}

func TestCrawlFollowsWindow(t *testing.T) {
	ctx := context.Background()
	in, tr := newTestIngester(t, map[string]string{
		portland.UpcomingIndexURL: "documents-upcoming.html",
		portland.PastIndexURL:     "documents-past-page0.html",
	})
	q := source.DiscoverQuery{Since: model.Date{Year: 2026, Month: 12, Day: 1}}
	stats, err := in.Crawl(ctx, q, CrawlOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if stats.IndexPages != 2 {
		t.Errorf("index pages = %d", stats.IndexPages)
	}
	// Documents are not in the fixtures, so each followed one is a 404.
	if len(stats.Errors) == 0 {
		t.Error("expected document fetches")
	}
	// The past listing's first page already reaches back before Dec 1,
	// so page 2 must not be requested.
	if tr.hits[portland.PastIndexURL+"?page=1"] != 0 {
		t.Error("crawl paged past the window")
	}
	for u := range tr.hits {
		if strings.Contains(u, "/council/documents/ordinance/passed/192259") {
			return // dated 2026-12-02, inside the window
		}
	}
	t.Error("in-window document 192259 was not requested")
}

func TestTestimonyAttachesToDocument(t *testing.T) {
	ctx := context.Background()
	testimonyURL := "https://www.portland.gov/council/documents/ordinance/passed/192251/testimony"
	in, _ := newTestIngester(t, map[string]string{docURL: "document-2026-312.html", testimonyURL: "testimony-2026-312.html"})
	if _, err := in.FetchURL(ctx, testimonyURL, false, source.DiscoverQuery{}); err != nil {
		t.Fatal(err) // document not stored yet: warns, does not fail
	}
	if _, err := in.FetchURL(ctx, docURL, false, source.DiscoverQuery{}); err != nil {
		t.Fatal(err)
	}
	out, err := in.FetchURL(ctx, testimonyURL, false, source.DiscoverQuery{})
	if err != nil {
		t.Fatal(err)
	}
	if out.Kind != source.KindTestimony || out.Testimony != 0 {
		t.Errorf("outcome = %+v", out)
	}
}

func TestCatalogWalkFetchesListingsOnly(t *testing.T) {
	ctx := context.Background()
	in, tr := newTestIngester(t, map[string]string{
		portland.UpcomingIndexURL: "documents-upcoming.html",
		portland.PastIndexURL:     "documents-past-page0.html",
		docURL:                    "document-2026-312.html",
	})
	stats, err := in.Crawl(ctx, source.DiscoverQuery{}, CrawlOptions{IndexOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	if stats.Catalog != 50 || stats.Documents != 0 {
		t.Errorf("catalog = %d, documents = %d", stats.Catalog, stats.Documents)
	}
	// With no window, every next page is walked (page 1 is not a fixture).
	if tr.hits[portland.PastIndexURL+"?page=1"] != 1 {
		t.Error("catalog walk did not page through the past listing")
	}
	for u := range tr.hits {
		if strings.Contains(u, "/council/documents/") && !strings.Contains(u, "page=") &&
			u != portland.UpcomingIndexURL && u != portland.PastIndexURL {
			t.Errorf("catalog walk fetched a document page: %s", u)
		}
	}
	m, err := in.Store.LookupCatalog(ctx, "192259")
	if err != nil || len(m) != 1 || m[0].Entry.ExternalID != "2026-401" {
		t.Fatalf("lookup 192259 = %+v, %v", m, err)
	}

	// Once a listed document is fetched, the lookup links to it.
	if _, err := in.FetchURL(ctx, docURL, false, source.DiscoverQuery{}); err != nil {
		t.Fatal(err)
	}
	in.Store.UpsertCatalog(ctx, []model.CatalogEntry{{AdapterID: portland.AdapterID, URL: docURL, ExternalID: "2026-312", SourceRecordID: m[0].Entry.SourceRecordID}})
	m, err = in.Store.LookupCatalog(ctx, "2026-312")
	if err != nil || len(m) != 1 || m[0].DocumentID == 0 {
		t.Errorf("lookup 2026-312 after fetch = %+v, %v", m, err)
	}
}

func TestCrawlSavesAgendas(t *testing.T) {
	ctx := context.Background()
	councilAgenda := portland.BaseURL + "/council/agenda/2026/12/9"
	in, tr := newTestIngester(t, map[string]string{
		portland.AgendaHomeURL: "agenda-home.html",
		councilAgenda:          "agenda-council-2026-12-9.html",
	})
	q := source.DiscoverQuery{Since: model.Date{Year: 2026, Month: 12, Day: 1}, Now: time.Date(2026, 12, 5, 18, 0, 0, 0, time.UTC)}
	stats, err := in.Crawl(ctx, q, CrawlOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if stats.Agendas != 1 {
		t.Errorf("agendas = %d, want 1 (errors %v)", stats.Agendas, stats.Errors)
	}
	if tr.hits[portland.BaseURL+"/council/agenda/public-works-committee"] != 1 {
		t.Error("committee agenda page not requested")
	}
	if tr.hits[portland.BaseURL+"/council/agenda/2026/9/30"] != 0 {
		t.Error("agenda before the window requested")
	}
	// The agenda's documents are followed (they 404 here).
	if tr.hits[portland.BaseURL+"/council/documents/report/accepted/2026-413"] != 1 {
		t.Error("agenda document not requested")
	}
	m, err := in.Store.Meeting(ctx, model.Date{Year: 2026, Month: 12, Day: 10}, "city-council")
	if err != nil {
		t.Fatal(err)
	}
	if m.AgendaItems != 4 || m.AgendaURL != councilAgenda {
		t.Errorf("Dec 10 session = %+v", m)
	}
	items, err := in.Store.MeetingAgenda(ctx, m.Date, m.BodyID)
	if err != nil || len(items) != 4 || items[1].Item.Number != "10" {
		t.Errorf("Dec 10 items = %+v, %v", items, err)
	}
}
