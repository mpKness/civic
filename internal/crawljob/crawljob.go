// Package crawljob runs crawls in the background for the web UI: one at a
// time, recorded in the crawl_run table, cancellable, with a live stream of
// progress events for any number of watchers.
package crawljob

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/mpKness/civic/internal/ingest"
	"github.com/mpKness/civic/internal/model"
	"github.com/mpKness/civic/internal/source"
	"github.com/mpKness/civic/internal/store"
)

// ErrBusy is returned by Start while another crawl is running.
var ErrBusy = errors.New("a crawl is already running")

// ErrNotRunning is returned by Cancel when the run is not active.
var ErrNotRunning = errors.New("that crawl is not running")

// Params are the options a person can set when starting a crawl.
type Params struct {
	Since     model.Date
	Until     model.Date
	Limit     int
	Testimony bool
	Files     bool
	Refresh   bool
	Adapter   string // one source's ID; "" crawls every source
}

// Validate checks p.
func (p Params) Validate() error {
	switch {
	case p.Since.IsZero():
		return errors.New("since is required")
	case !p.Until.IsZero() && p.Until.Before(p.Since):
		return errors.New("until is before since")
	case p.Limit < 0:
		return errors.New("limit must be 0 (no limit) or more")
	}
	return nil
}

// Event is one entry in a run's live stream.
type Event struct {
	Seq    int                `json:"seq"`
	Time   time.Time          `json:"time"`
	Type   string             `json:"type"` // "page" or "done"
	URL    string             `json:"url,omitempty"`
	Kind   string             `json:"kind,omitempty"`
	Result string             `json:"result,omitempty"` // fetched, cached, error
	Err    string             `json:"error,omitempty"`
	Queued int                `json:"queued"`
	Counts ingest.CrawlCounts `json:"counts"`
}

// Crawler is the part of ingest.Ingester the manager needs.
type Crawler interface {
	Crawl(ctx context.Context, q source.DiscoverQuery, opts ingest.CrawlOptions) (*ingest.CrawlStats, error)
}

// keepEvents is how many recent events a late watcher is sent.
const keepEvents = 300

// Manager starts crawls and fans out their progress.
type Manager struct {
	crawler Crawler
	store   *store.Store
	base    context.Context
	stop    context.CancelFunc
	now     func() time.Time

	mu     sync.Mutex
	active *job
	wg     sync.WaitGroup
}

type job struct {
	run    store.CrawlRun // ID, params and start time; totals are filled at the end
	cancel context.CancelFunc
	events []Event // the most recent keepEvents
	seq    int
	counts ingest.CrawlCounts
	queued int
	subs   map[chan Event]struct{}
	done   chan struct{}
}

// New returns a Manager. Runs left "running" by an earlier process are
// marked interrupted.
func New(c Crawler, st *store.Store) (*Manager, error) {
	if _, err := st.MarkInterruptedCrawlRuns(context.Background()); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	return &Manager{crawler: c, store: st, base: ctx, stop: cancel, now: time.Now}, nil
}

// Close cancels any running crawl and waits for it to be recorded.
func (m *Manager) Close() {
	m.stop()
	m.wg.Wait()
}

// Start begins a crawl in the background.
func (m *Manager) Start(p Params) (store.CrawlRun, error) {
	if err := p.Validate(); err != nil {
		return store.CrawlRun{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.active != nil {
		return store.CrawlRun{}, ErrBusy
	}
	if m.base.Err() != nil {
		return store.CrawlRun{}, errors.New("shutting down")
	}
	run := store.CrawlRun{
		Trigger: "web", Status: store.CrawlRunning, StartedAt: m.now().UTC(),
		Since: p.Since, Until: p.Until, Limit: p.Limit, Testimony: p.Testimony, Files: p.Files, Refresh: p.Refresh,
		Adapter: p.Adapter,
	}
	if err := m.store.InsertCrawlRun(context.Background(), &run); err != nil {
		return store.CrawlRun{}, err
	}
	ctx, cancel := context.WithCancel(m.base)
	j := &job{run: run, cancel: cancel, subs: map[chan Event]struct{}{}, done: make(chan struct{})}
	m.active = j
	m.wg.Add(1)
	go m.execute(ctx, j, p)
	return run, nil
}

func (m *Manager) execute(ctx context.Context, j *job, p Params) {
	defer m.wg.Done()
	q := source.DiscoverQuery{Since: p.Since, Until: p.Until, Now: m.now()}
	opts := ingest.CrawlOptions{AdapterID: p.Adapter, Testimony: p.Testimony, Files: p.Files, Refresh: p.Refresh, Limit: p.Limit,
		Progress: func(pr ingest.Progress) {
			m.publish(j, Event{Type: "page", URL: pr.URL, Kind: string(pr.Kind), Result: pr.Result, Err: pr.Err, Queued: pr.Queued, Counts: pr.Counts})
		}}
	stats, err := m.safeCrawl(ctx, q, opts)

	run := j.run
	run.FinishedAt = m.now().UTC()
	if stats != nil {
		run.IndexPages, run.Documents, run.TestimonyItems = stats.IndexPages, stats.Documents, stats.Testimony
		run.Agendas = stats.Agendas
		run.FilesFetched, run.FromCache, run.Errors, run.Unresolved = stats.Files, stats.FromCache, stats.Errors, stats.Unresolved
	}
	switch {
	case err == nil:
		run.Status = store.CrawlSucceeded
	case errors.Is(err, context.Canceled):
		run.Status = store.CrawlCancelled
	default:
		run.Status, run.Error = store.CrawlFailed, err.Error()
	}
	if err := m.store.FinishCrawlRun(context.Background(), &run); err != nil {
		msg := "saving the result: " + err.Error()
		if run.Error != "" {
			msg = run.Error + "; " + msg
		}
		run.Error = msg
	}

	m.mu.Lock()
	j.run = run
	m.publishLocked(j, Event{Type: "done", Queued: 0, Counts: countsOf(run)})
	for ch := range j.subs {
		close(ch)
	}
	j.subs = nil
	m.active = nil
	m.mu.Unlock()
	j.cancel()
	close(j.done)
}

// safeCrawl turns a panic in a parser into a failed run instead of a crashed server.
func (m *Manager) safeCrawl(ctx context.Context, q source.DiscoverQuery, opts ingest.CrawlOptions) (stats *ingest.CrawlStats, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("crawl crashed: %v", r)
		}
	}()
	return m.crawler.Crawl(ctx, q, opts)
}

func (m *Manager) publish(j *job, e Event) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.publishLocked(j, e)
}

func (m *Manager) publishLocked(j *job, e Event) {
	j.seq++
	e.Seq, e.Time = j.seq, m.now().UTC()
	j.counts, j.queued = e.Counts, e.Queued
	j.events = append(j.events, e)
	if len(j.events) > keepEvents {
		j.events = append(j.events[:0:0], j.events[len(j.events)-keepEvents:]...)
	}
	for ch := range j.subs {
		select {
		case ch <- e:
		default: // a slow watcher misses events rather than stalling the crawl
		}
	}
}

// Cancel stops the running crawl with the given ID.
func (m *Manager) Cancel(id model.ID) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.active == nil || m.active.run.ID != id {
		return ErrNotRunning
	}
	m.active.cancel()
	return nil
}

// Status is a live view of the running crawl.
type Status struct {
	Run    store.CrawlRun
	Counts ingest.CrawlCounts
	Queued int
}

// Active returns the running crawl, if any.
func (m *Manager) Active() (Status, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.active == nil {
		return Status{}, false
	}
	return Status{Run: m.active.run, Counts: m.active.counts, Queued: m.active.queued}, true
}

// Watch subscribes to the running crawl with the given ID. It returns the
// recent events and a channel of new ones, closed when the run ends or
// unsubscribe is called. ok is false if that run is not active.
func (m *Manager) Watch(id model.ID) (recent []Event, events <-chan Event, unsubscribe func(), ok bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	j := m.active
	if j == nil || j.run.ID != id {
		return nil, nil, nil, false
	}
	ch := make(chan Event, 64)
	j.subs[ch] = struct{}{}
	recent = append([]Event(nil), j.events...)
	var once sync.Once
	unsubscribe = func() {
		once.Do(func() {
			m.mu.Lock()
			defer m.mu.Unlock()
			if _, ok := j.subs[ch]; ok {
				delete(j.subs, ch)
				close(ch)
			}
		})
	}
	return recent, ch, unsubscribe, true
}

// Wait blocks until the running crawl (if any) finishes. For tests.
func (m *Manager) Wait() {
	m.mu.Lock()
	j := m.active
	m.mu.Unlock()
	if j != nil {
		<-j.done
	}
}

func countsOf(r store.CrawlRun) ingest.CrawlCounts {
	return ingest.CrawlCounts{IndexPages: r.IndexPages, Documents: r.Documents, Agendas: r.Agendas, Testimony: r.TestimonyItems,
		Files: r.FilesFetched, FromCache: r.FromCache, Errors: len(r.Errors)}
}
