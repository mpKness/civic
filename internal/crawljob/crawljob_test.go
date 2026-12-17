package crawljob

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/mpKness/civic/internal/ingest"
	"github.com/mpKness/civic/internal/model"
	"github.com/mpKness/civic/internal/source"
	"github.com/mpKness/civic/internal/store"
)

// fakeCrawler reports n pages, waiting for a tick between pages when step is set.
type fakeCrawler struct {
	pages    int
	step     chan struct{}
	err      error
	panic    bool
	pageErrs []string // page errors that don't stop the crawl
	got      ingest.CrawlOptions
}

func (f *fakeCrawler) Crawl(ctx context.Context, q source.DiscoverQuery, opts ingest.CrawlOptions) (*ingest.CrawlStats, error) {
	f.got = opts
	if f.panic {
		panic("boom")
	}
	st := &ingest.CrawlStats{Unresolved: map[string]int{"Smyth": 1}}
	for i := 0; i < f.pages; i++ {
		if f.step != nil {
			select {
			case <-f.step:
			case <-ctx.Done():
				return st, ctx.Err()
			}
		}
		st.Documents++
		opts.Progress(ingest.Progress{URL: "https://example.test/doc", Kind: source.KindDocument, Result: "fetched", Counts: st.Counts()})
	}
	st.Errors = append(st.Errors, f.pageErrs...)
	if f.err != nil {
		st.Errors = append(st.Errors, f.err.Error())
	}
	return st, f.err
}

func newManager(t *testing.T, c Crawler) (*Manager, *store.Store) {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "civic.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	m, err := New(c, st)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Close)
	return m, st
}

var nov1 = model.Date{Year: 2026, Month: 11, Day: 1}

func TestRunRecordsResult(t *testing.T) {
	c := &fakeCrawler{pages: 3}
	m, st := newManager(t, c)
	run, err := m.Start(Params{Since: nov1, Limit: 5, Testimony: true})
	if err != nil {
		t.Fatal(err)
	}
	m.Wait()
	if !c.got.Testimony || c.got.Limit != 5 || c.got.Files {
		t.Errorf("options = %+v", c.got)
	}
	got, err := st.CrawlRunByID(context.Background(), run.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != store.CrawlSucceeded || got.Documents != 3 || got.Trigger != "web" || got.FinishedAt.IsZero() || got.Unresolved["Smyth"] != 1 {
		t.Errorf("run = %+v", got)
	}
	if _, ok := m.Active(); ok {
		t.Error("still active after finishing")
	}
}

func TestPageErrorsAreFlagged(t *testing.T) {
	for _, tc := range []struct {
		pages  int
		status string
	}{{2, store.CrawlWithErrors}, {0, store.CrawlFailed}} {
		m, st := newManager(t, &fakeCrawler{pages: tc.pages, pageErrs: []string{"https://example.test/x: 403"}})
		run, err := m.Start(Params{Since: nov1})
		if err != nil {
			t.Fatal(err)
		}
		m.Wait()
		got, err := st.CrawlRunByID(context.Background(), run.ID)
		if err != nil {
			t.Fatal(err)
		}
		if got.Status != tc.status || len(got.Errors) != 1 {
			t.Errorf("%d pages: run = %+v, want %s", tc.pages, got, tc.status)
		}
	}
}

func TestOneAtATimeWatchAndCancel(t *testing.T) {
	c := &fakeCrawler{pages: 10, step: make(chan struct{})}
	m, st := newManager(t, c)
	run, err := m.Start(Params{Since: nov1})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Start(Params{Since: nov1}); !errors.Is(err, ErrBusy) {
		t.Errorf("second start: %v, want ErrBusy", err)
	}
	c.step <- struct{}{}
	c.step <- struct{}{}

	// Wait until both pages are published, then a late watcher gets them replayed.
	deadline := time.Now().Add(2 * time.Second)
	for {
		if s, _ := m.Active(); s.Counts.Documents == 2 || time.Now().After(deadline) {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	recent, events, unsubscribe, ok := m.Watch(run.ID)
	if !ok || len(recent) != 2 {
		t.Fatalf("watch: ok=%v recent=%d", ok, len(recent))
	}
	defer unsubscribe()
	if _, _, _, ok := m.Watch(run.ID + 1); ok {
		t.Error("watched a run that isn't active")
	}

	c.step <- struct{}{}
	if e := <-events; e.Type != "page" || e.Counts.Documents != 3 || e.Seq != 3 {
		t.Errorf("live event = %+v", e)
	}
	if err := m.Cancel(run.ID + 1); !errors.Is(err, ErrNotRunning) {
		t.Errorf("cancel wrong id: %v", err)
	}
	if err := m.Cancel(run.ID); err != nil {
		t.Fatal(err)
	}
	var last Event
	for e := range events {
		last = e
	}
	if last.Type != "done" {
		t.Errorf("last event = %+v, want done", last)
	}
	got, _ := st.CrawlRunByID(context.Background(), run.ID)
	if got.Status != store.CrawlCancelled || got.Documents != 3 {
		t.Errorf("run = %+v", got)
	}
	if _, err := m.Start(Params{Since: nov1}); err != nil {
		t.Errorf("start after cancel: %v", err)
	}
}

func TestFailuresAndPanics(t *testing.T) {
	c := &fakeCrawler{err: errors.New("site down")}
	m, st := newManager(t, c)
	run, _ := m.Start(Params{Since: nov1})
	m.Wait()
	got, _ := st.CrawlRunByID(context.Background(), run.ID)
	if got.Status != store.CrawlFailed || got.Error != "site down" {
		t.Errorf("failed run = %+v", got)
	}

	c.err, c.panic = nil, true
	run, _ = m.Start(Params{Since: nov1})
	m.Wait()
	got, _ = st.CrawlRunByID(context.Background(), run.ID)
	if got.Status != store.CrawlFailed || got.Error == "" {
		t.Errorf("panicking run = %+v", got)
	}
}

func TestValidateAndInterrupted(t *testing.T) {
	m, st := newManager(t, &fakeCrawler{})
	for _, p := range []Params{{}, {Since: nov1, Until: model.Date{Year: 2026, Month: 10, Day: 1}}, {Since: nov1, Limit: -1}} {
		if _, err := m.Start(p); err == nil {
			t.Errorf("Start(%+v) accepted", p)
		}
	}
	ctx := context.Background()
	stale := store.CrawlRun{Trigger: "web", Status: store.CrawlRunning, StartedAt: time.Now(), Since: nov1}
	if err := st.InsertCrawlRun(ctx, &stale); err != nil {
		t.Fatal(err)
	}
	if _, err := New(&fakeCrawler{}, st); err != nil {
		t.Fatal(err)
	}
	got, _ := st.CrawlRunByID(ctx, stale.ID)
	if got.Status != store.CrawlInterrupted {
		t.Errorf("stale run status = %q", got.Status)
	}
}

func TestCloseCancelsRunningCrawl(t *testing.T) {
	c := &fakeCrawler{pages: 5, step: make(chan struct{})}
	m, st := newManager(t, c)
	run, _ := m.Start(Params{Since: nov1})
	m.Close()
	got, _ := st.CrawlRunByID(context.Background(), run.ID)
	if got.Status != store.CrawlCancelled {
		t.Errorf("status after Close = %q", got.Status)
	}
	if _, err := m.Start(Params{Since: nov1}); err == nil {
		t.Error("Start accepted after Close")
	}
}
