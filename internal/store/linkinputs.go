package store

import (
	"context"
	"database/sql"

	"github.com/mpKness/civic/internal/model"
)

// DocFeatures is what the link suggester knows about one document.
type DocFeatures struct {
	ID         model.ID
	ExternalID string
	DocType    string
	Title      string
	ShortTitle string
	Department string
	Sponsor    string
	Meetings   []model.ID
	References []model.Reference
}

// LinkInputs loads every document's features for the link suggester.
func (s *Store) LinkInputs(ctx context.Context) ([]DocFeatures, error) {
	var out []DocFeatures
	idx := map[model.ID]int{}
	if err := s.each(ctx, `SELECT id, external_id, doc_type, title, short_title, department, introduced_by_text FROM document ORDER BY id`, nil, func(r *sql.Rows) error {
		var d DocFeatures
		if err := r.Scan(&d.ID, &d.ExternalID, &d.DocType, &d.Title, &d.ShortTitle, &d.Department, &d.Sponsor); err != nil {
			return err
		}
		idx[d.ID] = len(out)
		out = append(out, d)
		return nil
	}); err != nil {
		return nil, err
	}
	if err := s.each(ctx, `SELECT DISTINCT document_id, meeting_id FROM document_event WHERE meeting_id IS NOT NULL ORDER BY document_id, meeting_id`, nil, func(r *sql.Rows) error {
		var d, m model.ID
		if err := r.Scan(&d, &m); err != nil {
			return err
		}
		if i, ok := idx[d]; ok {
			out[i].Meetings = append(out[i].Meetings, m)
		}
		return nil
	}); err != nil {
		return nil, err
	}
	if err := s.each(ctx, `SELECT document_id, kind, value, context, source_record_id FROM document_reference ORDER BY id`, nil, func(r *sql.Rows) error {
		var x model.Reference
		if err := r.Scan(&x.DocumentID, &x.Kind, &x.Value, &x.Context, &x.SourceRecordID); err != nil {
			return err
		}
		if i, ok := idx[x.DocumentID]; ok {
			out[i].References = append(out[i].References, x)
		}
		return nil
	}); err != nil {
		return nil, err
	}
	return out, nil
}

// IdentifierIndex maps every stored identifier value to its document.
func (s *Store) IdentifierIndex(ctx context.Context) (map[string]model.ID, error) {
	out := map[string]model.ID{}
	err := s.each(ctx, `SELECT value, document_id FROM document_identifier ORDER BY document_id DESC`, nil, func(r *sql.Rows) error {
		var v string
		var id model.ID
		if err := r.Scan(&v, &id); err != nil {
			return err
		}
		out[v] = id
		return nil
	})
	return out, err
}

// CatalogNumbers returns every document number and final number in the catalog.
func (s *Store) CatalogNumbers(ctx context.Context) (map[string]bool, error) {
	out := map[string]bool{}
	err := s.each(ctx, `SELECT external_id, number FROM document_catalog`, nil, func(r *sql.Rows) error {
		var a, b string
		if err := r.Scan(&a, &b); err != nil {
			return err
		}
		if a != "" {
			out[a] = true
		}
		if b != "" {
			out[b] = true
		}
		return nil
	})
	return out, err
}
