package ingest

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"sort"
	"time"

	"github.com/mpKness/civic/internal/fetch"
	"github.com/mpKness/civic/internal/linking"
	"github.com/mpKness/civic/internal/source"
)

// CrawlOptions controls a crawl.
type CrawlOptions struct {
	AdapterID string        // empty: all adapters
	Testimony bool          // follow testimony pages
	Files     bool          // download attached files (PDFs)
	Refresh   bool          // refetch documents even if cached
	IndexTTL  time.Duration // how long a cached index page is trusted (default 1h)
	Limit     int           // stop after this many documents (0: no limit)
	// IndexOnly walks listing pages only, recording each listed document in
	// the catalog without fetching its page. With an empty window it walks
	// every page of every listing.
	IndexOnly bool
	// Progress, if set, is called after each page is handled, from the
	// crawling goroutine.
	Progress func(Progress)
}

// Progress reports one handled page during a crawl.
type Progress struct {
	URL    string
	Kind   source.PageKind
	Result string // "fetched", "cached" or "error"
	Err    string
	Queued int // pages still waiting
	Counts CrawlCounts
}

// CrawlCounts are the running totals of a crawl.
type CrawlCounts struct {
	IndexPages int `json:"indexPages"`
	Documents  int `json:"documents"`
	Agendas    int `json:"agendas"`
	Testimony  int `json:"testimony"`
	Files      int `json:"files"`
	FromCache  int `json:"fromCache"`
	Errors     int `json:"errors"`
}

// Counts returns the running totals.
func (s *CrawlStats) Counts() CrawlCounts {
	return CrawlCounts{IndexPages: s.IndexPages, Documents: s.Documents, Agendas: s.Agendas, Testimony: s.Testimony,
		Files: s.Files, FromCache: s.FromCache, Errors: len(s.Errors)}
}

// CrawlStats summarizes a crawl.
type CrawlStats struct {
	IndexPages int
	Documents  int
	Agendas    int
	Testimony  int
	Files      int
	Catalog    int // listing rows recorded
	FromCache  int
	Errors     []string
	Unresolved map[string]int
}

// Crawl discovers and ingests documents in the window q.
func (in *Ingester) Crawl(ctx context.Context, q source.DiscoverQuery, opts CrawlOptions) (*CrawlStats, error) {
	if opts.IndexTTL == 0 {
		opts.IndexTTL = time.Hour
	}
	stats := &CrawlStats{Unresolved: map[string]int{}}
	for _, a := range in.Registry.All() {
		if opts.AdapterID != "" && a.Info().ID != opts.AdapterID {
			continue
		}
		seeds, err := a.Seeds(q)
		if err != nil {
			return stats, err
		}
		if err := in.crawlAdapter(ctx, a, seeds, q, opts, stats); err != nil {
			return stats, err
		}
	}
	if stats.Documents > 0 || stats.Catalog > 0 {
		in.suggestLinks(ctx)
	}
	if stats.Documents > 0 && in.AfterCrawl != nil {
		in.AfterCrawl(ctx)
	}
	return stats, nil
}

// suggestLinks refreshes link suggestions after new data. A failure is
// logged, not returned: the crawl itself succeeded.
func (in *Ingester) suggestLinks(ctx context.Context) {
	res, err := linking.Suggest(ctx, in.Store)
	if err != nil {
		in.Log.Warn("link suggestions failed", "err", err)
		return
	}
	in.Log.Info("link suggestions", "citations", res.Cites, "related", res.Related, "new", res.Added, "withdrawn", res.Removed)
}

type queued struct {
	url  string
	kind source.PageKind
}

func (in *Ingester) crawlAdapter(ctx context.Context, a source.Adapter, seeds []string, q source.DiscoverQuery, opts CrawlOptions, stats *CrawlStats) error {
	visited := map[string]bool{}
	var queue []queued
	push := func(u string, k source.PageKind) {
		if !visited[u] {
			visited[u] = true
			queue = append(queue, queued{u, k})
		}
	}
	for _, s := range seeds {
		k := source.KindDocumentIndex
		if u, err := url.Parse(s); err == nil {
			if c, ok := a.Classify(u); ok {
				k = c
			}
		}
		if opts.IndexOnly && k != source.KindDocumentIndex {
			continue // index-only crawls build the document catalog only
		}
		push(s, k)
	}
	report := func(item queued, result string, err error) {
		if opts.Progress == nil {
			return
		}
		p := Progress{URL: item.url, Kind: item.kind, Result: result, Queued: len(queue), Counts: stats.Counts()}
		if err != nil {
			p.Err = err.Error()
		}
		opts.Progress(p)
	}
	for len(queue) > 0 {
		if err := ctx.Err(); err != nil {
			return err
		}
		item := queue[0]
		queue = queue[1:]
		if opts.Limit > 0 && stats.Documents >= opts.Limit && item.kind == source.KindDocument {
			continue
		}

		req := fetch.Request{URL: item.url, AdapterID: a.Info().ID, PageKind: string(item.kind), Refresh: opts.Refresh, Accept: a.Info().Accept, UserAgent: a.Info().UserAgent}
		switch item.kind {
		case source.KindDocumentIndex, source.KindAgendaIndex:
			req.TTL, req.Refresh = opts.IndexTTL, false
		case source.KindFile:
			req.TTL, req.Refresh = -1, false
		}
		res, err := in.Fetcher.Get(ctx, req)
		if err != nil {
			var he *fetch.HTTPError
			if errors.As(err, &he) && he.Status == 404 && item.kind == source.KindTestimony {
				continue // no testimony page for this document
			}
			if errors.Is(err, context.Canceled) {
				return err
			}
			stats.Errors = append(stats.Errors, err.Error())
			in.Log.Warn("fetch failed", "url", item.url, "err", err)
			report(item, "error", err)
			continue
		}
		if res.FromCache {
			stats.FromCache++
		}
		out, err := in.Process(ctx, a, res.Record, res.Body, q, in.FetchParts(a, opts.Refresh && item.kind == source.KindDocument))
		if err != nil {
			stats.Errors = append(stats.Errors, err.Error())
			in.Log.Warn("parse failed", "url", item.url, "err", err)
			report(item, "error", err)
			continue
		}
		switch item.kind {
		case source.KindDocumentIndex, source.KindAgendaIndex:
			stats.IndexPages++
			stats.Catalog += out.Catalog
		case source.KindAgenda:
			stats.Agendas += out.Agendas
		case source.KindDocument:
			stats.Documents += len(out.Documents)
		case source.KindTestimony:
			stats.Testimony += out.Testimony
		case source.KindFile:
			stats.Files++
		}
		for _, u := range out.Unresolved {
			stats.Unresolved[u]++
		}
		for _, l := range out.Links {
			switch {
			case opts.IndexOnly && l.Kind != source.KindDocumentIndex:
			case l.Kind == source.KindFile && opts.Files && item.kind == source.KindDocument:
				push(l.URL, l.Kind)
			case l.Kind == source.KindTestimony && !opts.Testimony:
			case l.Follow:
				push(l.URL, l.Kind)
			}
		}
		in.Log.Info("progress", "url", item.url, "queued", len(queue), "documents", stats.Documents)
		if res.FromCache {
			report(item, "cached", nil)
		} else {
			report(item, "fetched", nil)
		}
	}
	return nil
}

// Reparse re-runs the current parsers over the latest stored copy of every
// URL, without network access. Documents are parsed before testimony so
// testimony can attach to them.
func (in *Ingester) Reparse(ctx context.Context, adapterID string) (*CrawlStats, error) {
	recs, err := in.Store.LatestSourceRecords(ctx, adapterID)
	if err != nil {
		return nil, err
	}
	order := map[string]int{string(source.KindDocument): 0, string(source.KindTestimony): 2}
	sort.SliceStable(recs, func(i, j int) bool {
		oi, ok := order[recs[i].PageKind]
		if !ok {
			oi = 1
		}
		oj, ok := order[recs[j].PageKind]
		if !ok {
			oj = 1
		}
		return oi < oj
	})
	stats := &CrawlStats{Unresolved: map[string]int{}}
	for _, rec := range recs {
		a, ok := in.Registry.ByID(rec.AdapterID)
		if !ok {
			continue
		}
		body, err := in.Raw.Get(rec.SHA256)
		if err != nil {
			stats.Errors = append(stats.Errors, fmt.Sprintf("%s: %v", rec.URL, err))
			continue
		}
		out, err := in.Process(ctx, a, rec, body, source.DiscoverQuery{}, in.StoredParts())
		if err != nil {
			stats.Errors = append(stats.Errors, err.Error())
			continue
		}
		stats.Documents += len(out.Documents)
		stats.Agendas += out.Agendas
		stats.Testimony += out.Testimony
		for _, u := range out.Unresolved {
			stats.Unresolved[u]++
		}
	}
	in.suggestLinks(ctx)
	return stats, nil
}
