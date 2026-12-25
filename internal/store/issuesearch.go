package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/mpKness/civic/internal/model"
)

// IssueSearch is a search an Issue keeps watching: matching documents added
// after it was saved are suggested for the Issue (see package linking).
type IssueSearch struct {
	ID             model.ID
	IssueID        model.ID
	Query          string
	Topic          string // topic key, see package topic
	DocType        string
	AreaLayer      string
	AreaName       string
	JurisdictionID model.ID // 0: every council
	// After is the newest document when the search was saved. Those up to it
	// were there to pick from, so they are never suggested by the search.
	After model.ID
}

// Filter lists the documents the search suggests from, best match first.
// Topic is not part of it: topics are worked out in Go, not stored.
func (q IssueSearch) Filter() DocumentFilter {
	return DocumentFilter{Query: q.Query, DocType: q.DocType, AreaLayer: q.AreaLayer, AreaName: q.AreaName,
		JurisdictionID: q.JurisdictionID, After: q.After, Sort: SortRelevance, Limit: 1 << 30}
}

// IssueSearches lists the searches of approved issues; issueID 0 means all.
func (s *Store) IssueSearches(ctx context.Context, issueID model.ID) ([]IssueSearch, error) {
	var out []IssueSearch
	err := s.each(ctx, `SELECT q.id, q.issue_id, q.q, q.topic, q.doc_type, q.area_layer, q.area_name, q.jurisdiction_id, q.after_id
		FROM issue_search q JOIN issue i ON i.id = q.issue_id
		WHERE i.status = 'approved' AND (? = 0 OR q.issue_id = ?) ORDER BY q.id`, []any{issueID, issueID}, func(r *sql.Rows) error {
		var q IssueSearch
		if err := r.Scan(&q.ID, &q.IssueID, &q.Query, &q.Topic, &q.DocType, &q.AreaLayer, &q.AreaName, &q.JurisdictionID, &q.After); err != nil {
			return err
		}
		out = append(out, q)
		return nil
	})
	return out, err
}

// addIssueSearch saves q for an issue, starting from the newest document.
// Saving the same search again changes nothing.
func addIssueSearch(ctx context.Context, tx *sql.Tx, issueID model.ID, q IssueSearch) error {
	text := strings.TrimSpace(q.Query)
	if ftsQuery(text) == "" {
		return fmt.Errorf("%w: a search needs words to look for", ErrBadIssue)
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO issue_search (issue_id, q, topic, doc_type, area_layer, area_name, jurisdiction_id, after_id, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, (SELECT COALESCE(max(id), 0) FROM document), ?) ON CONFLICT DO NOTHING`,
		issueID, text, q.Topic, q.DocType, q.AreaLayer, q.AreaName, q.JurisdictionID, now())
	return err
}

// AddToIssue adds documents to an approved issue and, when search is not
// nil, has the issue watch it.
func (s *Store) AddToIssue(ctx context.Context, id model.ID, docs []model.ID, search *IssueSearch) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		var status string
		if err := tx.QueryRowContext(ctx, `SELECT status FROM issue WHERE id = ?`, id).Scan(&status); errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		if status != IssueApproved {
			return fmt.Errorf("%w: only an approved issue can be added to", ErrBadIssue)
		}
		return addToIssue(ctx, tx, id, docs, search)
	})
}

func addToIssue(ctx context.Context, tx *sql.Tx, id model.ID, docs []model.ID, search *IssueSearch) error {
	for _, d := range docs {
		if _, err := tx.ExecContext(ctx, `INSERT INTO issue_document (issue_id, document_id, status) VALUES (?, ?, 'approved')
			ON CONFLICT (issue_id, document_id) DO UPDATE SET status = 'approved'`, id, d); err != nil {
			return err
		}
	}
	if search != nil {
		return addIssueSearch(ctx, tx, id, *search)
	}
	return nil
}

// PassOver records documents the admin saw while picking and left out, so
// nothing (links included) suggests them for the issue. Documents already
// in it stay, and one passed over can still be added by hand.
func (s *Store) PassOver(ctx context.Context, issueID model.ID, docs []model.ID) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		for _, d := range docs {
			if _, err := tx.ExecContext(ctx, `INSERT INTO issue_document (issue_id, document_id, status) VALUES (?, ?, 'rejected')
				ON CONFLICT (issue_id, document_id) DO UPDATE SET status = 'rejected' WHERE status = 'suggested'`, issueID, d); err != nil {
				return err
			}
		}
		return nil
	})
}

// EditIssueSearch changes a watched search's words. What it has already
// passed by stays passed by.
func (s *Store) EditIssueSearch(ctx context.Context, issueID, searchID model.ID, query string) error {
	query = strings.TrimSpace(query)
	if ftsQuery(query) == "" {
		return fmt.Errorf("%w: a search needs words to look for", ErrBadIssue)
	}
	res, err := s.db.ExecContext(ctx, `UPDATE OR REPLACE issue_search SET q = ? WHERE id = ? AND issue_id = ?`, query, searchID, issueID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// DeleteIssueSearch stops watching a search and withdraws its undecided
// suggestions. Documents already added stay.
func (s *Store) DeleteIssueSearch(ctx context.Context, issueID, searchID model.ID) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `DELETE FROM issue_search WHERE id = ? AND issue_id = ?`, searchID, issueID)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrNotFound
		}
		_, err = tx.ExecContext(ctx, `DELETE FROM issue_document WHERE issue_id = ? AND search_id = ? AND status = 'suggested'`, issueID, searchID)
		return err
	})
}

// SyncSearchSuggestions replaces one issue's undecided search suggestions.
// Those made by links are left alone.
func (s *Store) SyncSearchSuggestions(ctx context.Context, issueID model.ID, members []MemberSuggestion) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM issue_document WHERE issue_id = ? AND search_id <> 0 AND status = 'suggested'`, issueID); err != nil {
			return err
		}
		for _, m := range members {
			if _, err := tx.ExecContext(ctx, `INSERT INTO issue_document (issue_id, document_id, status, evidence, search_id) VALUES (?, ?, 'suggested', ?, ?)
				ON CONFLICT DO NOTHING`, issueID, m.DocumentID, m.Evidence, m.SearchID); err != nil {
				return err
			}
		}
		return nil
	})
}
