package store

import (
	"context"
	"database/sql"
	"strings"

	"github.com/mpKness/civic/internal/model"
)

// DocumentFilter narrows ListDocuments. Zero values mean "any".
type DocumentFilter struct {
	Query   string // full text (see ftsQuery), plus exact numbers and title substrings
	Status  string // normalized status, e.g. "passed"
	DocType string
	Since   model.Date // last activity on or after
	Until   model.Date // last activity on or before
	// AreaLayer and AreaName keep documents with an approved link to that
	// area of the city, e.g. council_district "3".
	AreaLayer string
	AreaName  string
	// JurisdictionID keeps one government's documents.
	JurisdictionID model.ID
	// Emergency keeps emergency items: titles marked "*" or an emergency
	// document type.
	Emergency bool
	// CloseVotes keeps documents with a split roll call decided by
	// CloseMargin votes or fewer.
	CloseVotes  bool
	CloseMargin int
	// IDs keeps only these documents.
	IDs []model.ID
	// After keeps documents added to the database after this one.
	After model.ID
	// Sort is SortNewest (the default) or SortRelevance (best match first;
	// needs Query).
	Sort   string
	Limit  int // default 50
	Offset int
}

// Sort orders for DocumentFilter.
const (
	SortNewest    = "newest"
	SortRelevance = "relevance"
)

// DocumentSummary is one row of a document listing.
type DocumentSummary struct {
	ID             model.ID
	JurisdictionID model.ID
	ExternalID     string
	DocType        string
	Title          string
	ShortTitle     string
	Status         model.DocumentStatus
	StatusRaw      string
	LastActivity   model.Date // latest history date, else final action date
	Events         int
	Department     string
	// Snippet is a passage of the page text around the search words, with
	// them between SnippetOpen and SnippetClose; "" when the match is not
	// in the page text.
	Snippet string
}

// lastActivitySQL is the date a document was last acted on.
const lastActivitySQL = `COALESCE((SELECT MAX(e.occurred_on) FROM document_event e WHERE e.document_id = d.id AND e.occurred_on <> ''), d.final_action_date)`

// ListDocuments returns documents matching f, most recent activity first,
// and whether more rows follow.
func (s *Store) ListDocuments(ctx context.Context, f DocumentFilter) ([]DocumentSummary, bool, error) {
	if f.Limit <= 0 {
		f.Limit = 50
	}
	var where []string
	var args []any
	// The search join comes first in the query, so its argument does too.
	var join string
	var joinArgs []any
	if q := strings.TrimSpace(f.Query); q != "" {
		like := "%" + escapeLike(q) + "%"
		cond := `d.external_id = ? OR d.title LIKE ? ESCAPE '\' OR d.short_title LIKE ? ESCAPE '\'
			OR d.id IN (SELECT document_id FROM document_identifier WHERE value = ?)`
		args = append(args, q, like, like, q)
		if fq := ftsQuery(f.Query); fq != "" {
			join = `LEFT JOIN (SELECT rowid, bm25(document_fts, ` + bm25Weights + `) AS rank,
				snippet(document_fts, 3, '` + SnippetOpen + `', '` + SnippetClose + `', '…', 24) AS snip
				FROM document_fts WHERE document_fts MATCH ?) m ON m.rowid = d.id`
			joinArgs = append(joinArgs, fq)
			cond = `match_rank IS NOT NULL OR ` + cond
		}
		where = append(where, "("+cond+")")
	}
	if len(f.IDs) > 0 {
		ph := make([]string, len(f.IDs))
		for i, id := range f.IDs {
			ph[i] = "?"
			args = append(args, id)
		}
		where = append(where, `d.id IN (`+strings.Join(ph, ",")+`)`)
	}
	if f.After != 0 {
		where = append(where, `d.id > ?`)
		args = append(args, f.After)
	}
	if f.Status != "" {
		where = append(where, `d.status = ?`)
		args = append(args, f.Status)
	}
	if f.DocType != "" {
		where = append(where, `d.doc_type = ?`)
		args = append(args, f.DocType)
	}
	if !f.Since.IsZero() {
		where = append(where, `last_activity >= ?`)
		args = append(args, f.Since.String())
	}
	if !f.Until.IsZero() {
		where = append(where, `last_activity <= ?`)
		args = append(args, f.Until.String())
	}
	if f.JurisdictionID != 0 {
		where = append(where, `d.jurisdiction_id = ?`)
		args = append(args, f.JurisdictionID)
	}
	if f.Emergency {
		where = append(where, `(d.title LIKE '*%' OR d.doc_type LIKE '%emergency%')`)
	}
	if f.CloseVotes {
		where = append(where, `d.id IN (SELECT e.document_id FROM document_event e JOIN roll_call rc ON rc.event_id = e.id
			JOIN (SELECT roll_call_id, SUM(value = 'yes') AS y, SUM(value = 'no') AS n FROM vote GROUP BY roll_call_id) t ON t.roll_call_id = rc.id
			WHERE t.y > 0 AND t.n > 0 AND abs(t.y - t.n) <= ?)`)
		args = append(args, f.CloseMargin)
	}
	if f.AreaLayer != "" {
		where = append(where, `d.id IN (SELECT document_id FROM document_area WHERE status = 'approved' AND layer = ? AND name = ?)`)
		args = append(args, f.AreaLayer, f.AreaName)
	}
	q := `SELECT * FROM (
		SELECT d.id, d.jurisdiction_id, d.external_id, d.doc_type, d.title, d.status, d.status_raw, d.short_title,
			` + lastActivitySQL + ` AS last_activity,
			(SELECT count(*) FROM document_event e WHERE e.document_id = d.id) AS events, d.department,
			` + matchCols(join) + `
		FROM document d ` + join + `) d`
	if len(where) > 0 {
		q += " WHERE " + strings.Join(where, " AND ")
	}
	if f.Sort == SortRelevance && join != "" {
		// Exact number matches first, then the best text matches.
		q += ` ORDER BY (external_id = ?) DESC, match_rank IS NULL, match_rank, last_activity DESC, external_id DESC`
		args = append(args, strings.TrimSpace(f.Query))
	} else {
		q += ` ORDER BY last_activity DESC, external_id DESC`
	}
	q += ` LIMIT ? OFFSET ?`
	args = append(append(joinArgs, args...), f.Limit+1, f.Offset)

	var out []DocumentSummary
	err := s.each(ctx, q, args, func(r *sql.Rows) error {
		var d DocumentSummary
		var status, last string
		var snip sql.NullString
		var rank sql.NullFloat64
		if err := r.Scan(&d.ID, &d.JurisdictionID, &d.ExternalID, &d.DocType, &d.Title, &status, &d.StatusRaw, &d.ShortTitle, &last, &d.Events, &d.Department, &rank, &snip); err != nil {
			return err
		}
		if strings.Contains(snip.String, SnippetOpen) {
			d.Snippet = snip.String
		}
		d.Status, d.LastActivity = model.DocumentStatus(status), dateOf(last)
		out = append(out, d)
		return nil
	})
	if err != nil {
		return nil, false, err
	}
	more := len(out) > f.Limit
	if more {
		out = out[:f.Limit]
	}
	return out, more, nil
}

// DocumentFacets returns the distinct statuses and document types present,
// for filter menus.
// jurisdictionID 0 means every government.
func (s *Store) DocumentFacets(ctx context.Context, jurisdictionID model.ID) (statuses, types []string, err error) {
	args := []any{jurisdictionID, jurisdictionID}
	err = s.each(ctx, `SELECT DISTINCT status FROM document WHERE status <> '' AND (? = 0 OR jurisdiction_id = ?) ORDER BY 1`, args, func(r *sql.Rows) error {
		var v string
		if err := r.Scan(&v); err != nil {
			return err
		}
		statuses = append(statuses, v)
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	err = s.each(ctx, `SELECT DISTINCT doc_type FROM document WHERE doc_type <> '' AND (? = 0 OR jurisdiction_id = ?) ORDER BY 1`, args, func(r *sql.Rows) error {
		var v string
		if err := r.Scan(&v); err != nil {
			return err
		}
		types = append(types, v)
		return nil
	})
	return statuses, types, err
}

// PersonNames maps person IDs to display names.
func (s *Store) PersonNames(ctx context.Context) (map[model.ID]string, error) {
	out := map[model.ID]string{}
	err := s.each(ctx, `SELECT id, display_name FROM person`, nil, func(r *sql.Rows) error {
		var id model.ID
		var n string
		if err := r.Scan(&id, &n); err != nil {
			return err
		}
		out[id] = n
		return nil
	})
	return out, err
}

// matchCols selects the search rank and snippet, or NULLs without a search.
func matchCols(join string) string {
	if join == "" {
		return `NULL AS match_rank, NULL AS snip`
	}
	return `m.rank AS match_rank, m.snip AS snip`
}

func escapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

// SubmitterName is one distinct testimony submitter name and how it was
// classified.
type SubmitterName struct {
	Name         string
	Kind         model.SubmitterKind
	Organization string
	ClassifiedBy string
	Count        int
}

// SubmitterNames lists distinct testimony submitter names, most frequent first.
func (s *Store) SubmitterNames(ctx context.Context, kind, by string) ([]SubmitterName, error) {
	var out []SubmitterName
	err := s.each(ctx, `
		SELECT submitter_name, submitter_kind, organization, classified_by, count(*)
		FROM testimony
		WHERE (? = '' OR submitter_kind = ?) AND (? = '' OR classified_by = ?)
		GROUP BY submitter_name, submitter_kind, organization, classified_by
		ORDER BY count(*) DESC, submitter_name`, []any{kind, kind, by, by}, func(r *sql.Rows) error {
		var n SubmitterName
		var k string
		if err := r.Scan(&n.Name, &k, &n.Organization, &n.ClassifiedBy, &n.Count); err != nil {
			return err
		}
		n.Kind = model.SubmitterKind(k)
		out = append(out, n)
		return nil
	})
	return out, err
}
