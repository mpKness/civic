package store

import (
	"context"
	"testing"
	"time"

	"github.com/mpKness/civic/internal/model"
)

func TestCoverage(t *testing.T) {
	ctx := context.Background()
	s := openTest(t)
	d := func(m time.Month, day int) model.Date { return model.Date{Year: 2026, Month: m, Day: day} }
	run := func(status string, since, until model.Date, limit int, started time.Time) {
		t.Helper()
		r := &CrawlRun{Trigger: "cli", Status: CrawlRunning, StartedAt: started, Since: since, Until: until, Limit: limit}
		must(t, s.InsertCrawlRun(ctx, r))
		r.Status, r.FinishedAt = status, started.Add(time.Minute)
		must(t, s.FinishCrawlRun(ctx, r))
	}
	dec3 := time.Date(2026, 12, 3, 4, 0, 0, 0, time.UTC)
	run(CrawlSucceeded, d(9, 1), d(9, 30), 0, dec3)
	run(CrawlSucceeded, d(10, 1), d(10, 15), 0, dec3)    // touches the first: merged
	run(CrawlSucceeded, d(11, 1), model.Date{}, 0, dec3) // open-ended: to the day it ran
	run(CrawlSucceeded, d(10, 20), d(10, 25), 5, dec3)   // limited: partial
	run(CrawlCancelled, d(11, 5), d(11, 10), 0, dec3)    // inside a complete range: dropped
	run(CrawlRunning, d(1, 1), d(1, 2), 0, dec3)         // still running: ignored

	c, err := s.Coverage(ctx, CoverageFilter{})
	must(t, err)
	want := []DateRange{{d(9, 1), d(10, 15)}, {d(11, 1), d(12, 3)}}
	if len(c.Complete) != 2 || c.Complete[0] != want[0] || c.Complete[1] != want[1] {
		t.Errorf("complete = %v", c.Complete)
	}
	if len(c.Gaps) != 1 || c.Gaps[0] != (DateRange{d(10, 16), d(10, 31)}) {
		t.Errorf("gaps = %v", c.Gaps)
	}
	if len(c.Partial) != 1 || c.Partial[0] != (DateRange{d(10, 20), d(10, 25)}) {
		t.Errorf("partial = %v", c.Partial)
	}
	if !c.LastCrawled.Equal(dec3.Add(time.Minute)) {
		t.Errorf("last crawled = %v", c.LastCrawled)
	}
}
