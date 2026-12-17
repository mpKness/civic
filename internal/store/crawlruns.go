package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/mpKness/civic/internal/model"
)

// Crawl run statuses.
const (
	CrawlRunning     = "running"
	CrawlSucceeded   = "succeeded"
	CrawlWithErrors  = "with_errors" // finished, but some pages could not be fetched or parsed
	CrawlFailed      = "failed"
	CrawlCancelled   = "cancelled"
	CrawlInterrupted = "interrupted" // the process stopped while it was running
)

// CrawlRun is the record of one crawl.
type CrawlRun struct {
	ID         model.ID
	Trigger    string
	Status     string
	StartedAt  time.Time
	FinishedAt time.Time
	Since      model.Date
	Until      model.Date
	Limit      int
	Testimony  bool
	Files      bool
	Refresh    bool
	Adapter    string // "" for every adapter

	IndexPages     int
	Documents      int
	Agendas        int
	TestimonyItems int
	FilesFetched   int
	FromCache      int
	Errors         []string
	Unresolved     map[string]int
	Error          string // why the run failed, if it did
}

// CrawlFinished reports whether status is a run that went to the end, with
// or without page errors.
func CrawlFinished(status string) bool {
	return status == CrawlSucceeded || status == CrawlWithErrors
}

// SetOutcome sets r.Status (and r.Error) from what the crawl returned. Set
// the totals and r.Errors first: a run that ended without an error but hit
// page errors is "with_errors", or "failed" if no page loaded at all.
func (r *CrawlRun) SetOutcome(err error) {
	switch {
	case errors.Is(err, context.Canceled):
		r.Status = CrawlCancelled
	case err != nil:
		r.Status, r.Error = CrawlFailed, err.Error()
	case len(r.Errors) > 0 && r.IndexPages == 0 && r.Documents == 0 && r.Agendas == 0 && r.FromCache == 0:
		r.Status = CrawlFailed
		if len(r.Errors) == 1 {
			r.Error = "the only page requested failed"
		} else {
			r.Error = fmt.Sprintf("all %d pages requested failed", len(r.Errors))
		}
	case len(r.Errors) > 0:
		r.Status = CrawlWithErrors
	default:
		r.Status = CrawlSucceeded
	}
}

// maxStoredErrors caps how many page errors are kept per run.
const maxStoredErrors = 200

// InsertCrawlRun records a new run and sets r.ID.
func (s *Store) InsertCrawlRun(ctx context.Context, r *CrawlRun) error {
	res, err := s.db.ExecContext(ctx, `
		INSERT INTO crawl_run (trigger, status, started_at, since, until, doc_limit, testimony, files, refresh, adapter)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		r.Trigger, r.Status, timeStr(r.StartedAt), r.Since.String(), r.Until.String(), r.Limit,
		boolInt(r.Testimony), boolInt(r.Files), boolInt(r.Refresh), r.Adapter)
	if err != nil {
		return err
	}
	r.ID, err = res.LastInsertId()
	return err
}

// FinishCrawlRun saves a run's outcome and totals.
func (s *Store) FinishCrawlRun(ctx context.Context, r *CrawlRun) error {
	errs := r.Errors
	if len(errs) > maxStoredErrors {
		errs = errs[:maxStoredErrors]
	}
	if errs == nil {
		errs = []string{}
	}
	unresolved := r.Unresolved
	if unresolved == nil {
		unresolved = map[string]int{}
	}
	ej, err := json.Marshal(errs)
	if err != nil {
		return err
	}
	uj, err := json.Marshal(unresolved)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `
		UPDATE crawl_run SET status = ?, finished_at = ?, index_pages = ?, documents = ?, agendas = ?, testimony_items = ?,
			files_fetched = ?, from_cache = ?, errors_json = ?, unresolved_json = ?, error = ?
		WHERE id = ?`,
		r.Status, timeStr(r.FinishedAt), r.IndexPages, r.Documents, r.Agendas, r.TestimonyItems, r.FilesFetched, r.FromCache,
		string(ej), string(uj), r.Error, r.ID)
	return err
}

// MarkInterruptedCrawlRuns marks runs still "running" as interrupted. Call it
// when a process that runs crawls starts, since no run can survive a restart.
func (s *Store) MarkInterruptedCrawlRuns(ctx context.Context) (int64, error) {
	res, err := s.db.ExecContext(ctx, `UPDATE crawl_run SET status = ?, finished_at = ? WHERE status = ?`,
		CrawlInterrupted, now(), CrawlRunning)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

const crawlRunCols = `id, trigger, status, started_at, finished_at, since, until, doc_limit, testimony, files, refresh,
	index_pages, documents, agendas, testimony_items, files_fetched, from_cache, errors_json, unresolved_json, error, adapter`

func scanCrawlRun(row interface{ Scan(...any) error }) (CrawlRun, error) {
	var r CrawlRun
	var started, finished, since, until, ej, uj string
	var testimony, files, refresh int
	err := row.Scan(&r.ID, &r.Trigger, &r.Status, &started, &finished, &since, &until, &r.Limit, &testimony, &files, &refresh,
		&r.IndexPages, &r.Documents, &r.Agendas, &r.TestimonyItems, &r.FilesFetched, &r.FromCache, &ej, &uj, &r.Error, &r.Adapter)
	if err != nil {
		return r, err
	}
	r.StartedAt, r.FinishedAt = timeOf(started), timeOf(finished)
	r.Since, r.Until = dateOf(since), dateOf(until)
	r.Testimony, r.Files, r.Refresh = testimony == 1, files == 1, refresh == 1
	if err := json.Unmarshal([]byte(ej), &r.Errors); err != nil {
		return r, err
	}
	if err := json.Unmarshal([]byte(uj), &r.Unresolved); err != nil {
		return r, err
	}
	return r, nil
}

// CrawlRuns returns the most recent runs, newest first.
func (s *Store) CrawlRuns(ctx context.Context, limit int) ([]CrawlRun, error) {
	var out []CrawlRun
	err := s.each(ctx, `SELECT `+crawlRunCols+` FROM crawl_run ORDER BY id DESC LIMIT ?`, []any{limit}, func(r *sql.Rows) error {
		run, err := scanCrawlRun(r)
		if err != nil {
			return err
		}
		out = append(out, run)
		return nil
	})
	return out, err
}

// CrawlRunByID returns one run.
func (s *Store) CrawlRunByID(ctx context.Context, id model.ID) (CrawlRun, error) {
	r, err := scanCrawlRun(s.db.QueryRowContext(ctx, `SELECT `+crawlRunCols+` FROM crawl_run WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return r, ErrNotFound
	}
	return r, err
}
