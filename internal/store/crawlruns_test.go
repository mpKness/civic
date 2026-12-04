package store

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/mpKness/civic/internal/model"
)

func TestCrawlRuns(t *testing.T) {
	ctx := context.Background()
	s := openTest(t)
	start := time.Date(2026, 12, 4, 6, 0, 0, 0, time.UTC)
	r := CrawlRun{Trigger: "cli", Status: CrawlRunning, StartedAt: start, Since: model.Date{Year: 2026, Month: 11, Day: 1}, Limit: 5, Testimony: true}
	must(t, s.InsertCrawlRun(ctx, &r))
	if r.ID == 0 {
		t.Fatal("no ID")
	}
	got, err := s.CrawlRunByID(ctx, r.ID)
	must(t, err)
	if got.Status != CrawlRunning || got.Errors != nil && len(got.Errors) != 0 || !got.StartedAt.Equal(start) || got.Limit != 5 || !got.Testimony || !got.Until.IsZero() {
		t.Errorf("inserted = %+v", got)
	}

	for i := 0; i < maxStoredErrors+10; i++ {
		r.Errors = append(r.Errors, fmt.Sprintf("error %d", i))
	}
	r.Status, r.FinishedAt, r.Documents, r.Unresolved = CrawlSucceeded, start.Add(time.Minute), 7, map[string]int{"Smyth": 2}
	must(t, s.FinishCrawlRun(ctx, &r))
	got, err = s.CrawlRunByID(ctx, r.ID)
	must(t, err)
	if got.Status != CrawlSucceeded || got.Documents != 7 || len(got.Errors) != maxStoredErrors || got.Unresolved["Smyth"] != 2 || !got.FinishedAt.Equal(start.Add(time.Minute)) {
		t.Errorf("finished = %+v", got)
	}

	r2 := CrawlRun{Trigger: "web", Status: CrawlRunning, StartedAt: start, Since: r.Since}
	must(t, s.InsertCrawlRun(ctx, &r2))
	n, err := s.MarkInterruptedCrawlRuns(ctx)
	must(t, err)
	runs, err := s.CrawlRuns(ctx, 10)
	must(t, err)
	if n != 1 || len(runs) != 2 || runs[0].ID != r2.ID || runs[0].Status != CrawlInterrupted || runs[1].Status != CrawlSucceeded {
		t.Errorf("n=%d runs=%+v", n, runs)
	}
	if _, err := s.CrawlRunByID(ctx, 999); err != ErrNotFound {
		t.Errorf("missing run: %v", err)
	}
}
