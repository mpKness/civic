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

func TestSetOutcome(t *testing.T) {
	two := []string{"a: 403", "b: 403"}
	for _, tc := range []struct {
		name   string
		run    CrawlRun
		err    error
		status string
		msg    string
	}{
		{"clean", CrawlRun{Documents: 3}, nil, CrawlSucceeded, ""},
		{"some pages failed", CrawlRun{Documents: 3, Errors: two}, nil, CrawlWithErrors, ""},
		{"only cache loaded", CrawlRun{FromCache: 1, Errors: two}, nil, CrawlWithErrors, ""},
		{"every page failed", CrawlRun{Errors: two}, nil, CrawlFailed, "all 2 pages requested failed"},
		{"the one page failed", CrawlRun{Errors: two[:1]}, nil, CrawlFailed, "the only page requested failed"},
		{"cancelled", CrawlRun{Errors: two}, context.Canceled, CrawlCancelled, ""},
		{"crawl error", CrawlRun{Documents: 1}, fmt.Errorf("boom"), CrawlFailed, "boom"},
	} {
		r := tc.run
		r.SetOutcome(tc.err)
		if r.Status != tc.status || r.Error != tc.msg {
			t.Errorf("%s: status %q error %q, want %q %q", tc.name, r.Status, r.Error, tc.status, tc.msg)
		}
	}
}

// Runs recorded before "with_errors" existed are corrected by the migration.
func TestWithErrorsMigration(t *testing.T) {
	ctx := context.Background()
	s := openTest(t)
	start := time.Date(2026, 12, 4, 6, 0, 0, 0, time.UTC)
	add := func(docs int, errs ...string) model.ID {
		r := CrawlRun{Trigger: "cli", Status: CrawlRunning, StartedAt: start, Since: model.Date{Year: 2026, Month: 11, Day: 1}}
		must(t, s.InsertCrawlRun(ctx, &r))
		r.Status, r.FinishedAt, r.Documents, r.Errors = CrawlSucceeded, start, docs, errs
		must(t, s.FinishCrawlRun(ctx, &r))
		return r.ID
	}
	clean, partial, blocked := add(4), add(4, "x: 500"), add(0, "x: 403", "y: 403")
	body, err := migrationFS.ReadFile("migrations/0011_crawl_run_with_errors.sql")
	must(t, err)
	_, err = s.db.ExecContext(ctx, string(body))
	must(t, err)
	for id, want := range map[model.ID]string{clean: CrawlSucceeded, partial: CrawlWithErrors, blocked: CrawlFailed} {
		got, err := s.CrawlRunByID(ctx, id)
		must(t, err)
		if got.Status != want {
			t.Errorf("run %d: %q, want %q", id, got.Status, want)
		}
		if want == CrawlFailed && got.Error != "all 2 pages requested failed" {
			t.Errorf("blocked run error = %q", got.Error)
		}
	}
}
