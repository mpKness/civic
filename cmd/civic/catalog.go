package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"strings"
	"time"

	"github.com/mpKness/civic/internal/ingest"
	"github.com/mpKness/civic/internal/source"
)

// catalog walks every page of the source listings and records each listed
// document (number, title, URL, date) without fetching its page. With an
// argument it looks a number up instead.
func (a *app) catalog(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("catalog", flag.ContinueOnError)
	if err := fs.Parse(args); err != nil {
		return err
	}
	switch fs.NArg() {
	case 0:
	case 1:
		return a.catalogLookup(ctx, fs.Arg(0))
	default:
		return errors.New("usage: civic catalog [<number>]")
	}
	start := time.Now()
	stats, err := a.ingest.Crawl(ctx, source.DiscoverQuery{Now: start}, ingest.CrawlOptions{IndexOnly: true})
	if stats != nil {
		fmt.Fprintf(a.out, "catalog: %d listing pages (%d from cache), %d rows in %s\n",
			stats.IndexPages, stats.FromCache, stats.Catalog, time.Since(start).Round(time.Second))
		for _, e := range stats.Errors {
			fmt.Fprintln(a.out, "  error:", e)
		}
	}
	if err != nil {
		return err
	}
	sum, err := a.store.CatalogSummary(ctx)
	if err != nil {
		return err
	}
	fmt.Fprintf(a.out, "catalog holds %d documents listed %s to %s; %d of them fetched\n", sum.Entries, sum.Earliest, sum.Latest, sum.Fetched)
	return nil
}

func (a *app) catalogLookup(ctx context.Context, value string) error {
	matches, err := a.store.LookupCatalog(ctx, strings.TrimSpace(value))
	if err != nil {
		return err
	}
	if len(matches) == 0 {
		fmt.Fprintf(a.out, "%s: not in the catalog (older than the listings, or run civic catalog)\n", value)
		return nil
	}
	for _, m := range matches {
		e := m.Entry
		id := e.ExternalID
		if e.Number != "" {
			id += " (" + strings.ReplaceAll(e.DocType, "_", " ") + " " + e.Number + ")"
		}
		state := "not fetched"
		if m.DocumentID != 0 {
			state = "fetched"
		}
		fmt.Fprintf(a.out, "%s  [%s, %s, %s]\n%s\n%s\n", id, firstNonEmpty(e.Disposition, "no disposition"), e.ListedDate, state, e.Title, e.URL)
	}
	return nil
}
