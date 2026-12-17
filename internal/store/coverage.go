package store

import (
	"context"
	"database/sql"
	"sort"
	"strings"
	"time"

	"github.com/mpKness/civic/internal/model"
)

// DateRange is an inclusive range of dates.
type DateRange struct {
	From, To model.Date
}

// Coverage says which dates the stored data covers, so readers know what
// they are looking at.
type Coverage struct {
	// Complete are the merged date ranges of crawls that finished without a
	// document limit: every document acted on in these ranges was fetched.
	Complete []DateRange
	// Gaps are the dates between complete ranges.
	Gaps []DateRange
	// Partial are ranges of crawls that stopped early or had a document
	// limit. They fetched the newest documents in the range, but maybe not all.
	Partial []DateRange
	// LastCrawled is when the latest successful crawl finished.
	LastCrawled time.Time
	// Activity is the span of the documents' last action dates, and
	// LastFetched the newest stored page. They describe the data even when
	// no crawl was recorded (for example, a database filled by civic fetch
	// or by crawls from before crawls were recorded).
	Activity    DateRange
	LastFetched time.Time
	Documents   int
}

// CoverageFilter narrows Coverage to one government. Zero values mean all.
type CoverageFilter struct {
	JurisdictionID model.ID
	Adapters       []string // adapters that feed it; crawls of every adapter count too
}

// Coverage works out what the stored data covers. today is used as the end
// of crawls run without an end date (they reach the day they ran).
func (s *Store) Coverage(ctx context.Context, f CoverageFilter) (Coverage, error) {
	var c Coverage
	var complete, partial []DateRange
	runs := `SELECT status, started_at, finished_at, since, until, doc_limit FROM crawl_run WHERE status <> ?`
	runArgs := []any{CrawlRunning}
	fetched := `SELECT MAX(fetched_at) FROM source_record`
	var fetchedArgs []any
	if f.JurisdictionID != 0 {
		marks := strings.TrimSuffix(strings.Repeat("?,", len(f.Adapters)), ",")
		if marks == "" {
			marks = "''"
		}
		runs += ` AND (adapter = '' OR adapter IN (` + marks + `))`
		fetched += ` WHERE adapter_id IN (` + marks + `)`
		for _, a := range f.Adapters {
			runArgs = append(runArgs, a)
			fetchedArgs = append(fetchedArgs, a)
		}
	}
	err := s.each(ctx, runs, runArgs, func(r *sql.Rows) error {
		var status, started, finished, since, until string
		var limit int
		if err := r.Scan(&status, &started, &finished, &since, &until, &limit); err != nil {
			return err
		}
		dr := DateRange{From: dateOf(since), To: dateOf(until)}
		if dr.To.IsZero() {
			dr.To = model.DateOf(timeOf(started).UTC())
		}
		if dr.From.IsZero() || dr.To.Before(dr.From) {
			return nil
		}
		if CrawlFinished(status) && limit == 0 { // page errors are reported on the Crawls page, not here
			complete = append(complete, dr)
			if t := timeOf(finished); t.After(c.LastCrawled) {
				c.LastCrawled = t
			}
		} else {
			partial = append(partial, dr)
		}
		return nil
	})
	if err != nil {
		return c, err
	}
	c.Complete = mergeRanges(complete)
	for i := 1; i < len(c.Complete); i++ {
		c.Gaps = append(c.Gaps, DateRange{From: addDays(c.Complete[i-1].To, 1), To: addDays(c.Complete[i].From, -1)})
	}
	// Partial runs only matter where no complete crawl covers them.
	for _, p := range mergeRanges(partial) {
		if !covered(c.Complete, p) {
			c.Partial = append(c.Partial, p)
		}
	}

	var lo, hi sql.NullString
	if err := s.db.QueryRowContext(ctx, `SELECT count(*), MIN(la), MAX(la) FROM (SELECT `+lastActivitySQL+` AS la FROM document d
		WHERE ? = 0 OR d.jurisdiction_id = ?) WHERE la <> ''`, f.JurisdictionID, f.JurisdictionID).
		Scan(&c.Documents, &lo, &hi); err != nil {
		return c, err
	}
	c.Activity = DateRange{From: dateOf(lo.String), To: dateOf(hi.String)}
	var last sql.NullString
	if err := s.db.QueryRowContext(ctx, fetched, fetchedArgs...).Scan(&last); err != nil {
		return c, err
	}
	c.LastFetched = timeOf(last.String)
	return c, nil
}

func addDays(d model.Date, n int) model.Date { return model.DateOf(d.Time().AddDate(0, 0, n)) }

// mergeRanges sorts ranges and joins those that overlap or touch.
func mergeRanges(rs []DateRange) []DateRange {
	sort.Slice(rs, func(i, j int) bool { return rs[i].From.Before(rs[j].From) })
	var out []DateRange
	for _, r := range rs {
		if n := len(out); n > 0 && !addDays(out[n-1].To, 1).Before(r.From) {
			if out[n-1].To.Before(r.To) {
				out[n-1].To = r.To
			}
			continue
		}
		out = append(out, r)
	}
	return out
}

func covered(rs []DateRange, p DateRange) bool {
	for _, r := range rs {
		if !p.From.Before(r.From) && !r.To.Before(p.To) {
			return true
		}
	}
	return false
}
