package store

import (
	"context"
	"database/sql"
	"time"

	"github.com/mpKness/civic/internal/model"
)

// UpsertCatalog records listing rows. A row seen in an older fetch (lower
// source record id) never overwrites one seen in a newer fetch, so
// reparsing old listing pages can't roll the catalog back.
func (s *Store) UpsertCatalog(ctx context.Context, entries []model.CatalogEntry) error {
	if len(entries) == 0 {
		return nil
	}
	return s.tx(ctx, func(tx *sql.Tx) error {
		stmt, err := tx.PrepareContext(ctx, `
INSERT INTO document_catalog (adapter_id, key, url, external_id, number, doc_type, title, disposition, listed_date, source_record_id, seen_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (adapter_id, key) DO UPDATE SET
    url = excluded.url, external_id = excluded.external_id, number = excluded.number,
    doc_type = excluded.doc_type, title = excluded.title, disposition = excluded.disposition,
    listed_date = excluded.listed_date, source_record_id = excluded.source_record_id, seen_at = excluded.seen_at
WHERE excluded.source_record_id >= document_catalog.source_record_id`)
		if err != nil {
			return err
		}
		defer stmt.Close()
		for _, e := range entries {
			key := e.ExternalID
			if key == "" {
				key = e.URL
			}
			seen := e.SeenAt
			if seen.IsZero() {
				seen = time.Now()
			}
			if _, err := stmt.ExecContext(ctx, e.AdapterID, key, e.URL, e.ExternalID, e.Number, e.DocType, e.Title,
				e.Disposition, e.ListedDate.String(), e.SourceRecordID, timeStr(seen)); err != nil {
				return err
			}
		}
		return nil
	})
}

// CatalogMatch is what a document number or final number refers to.
type CatalogMatch struct {
	Entry      model.CatalogEntry
	DocumentID model.ID // the stored document, 0 if its page hasn't been fetched
}

// LookupCatalog finds catalog rows whose document number or final number
// is value, and the stored document for each, if any.
func (s *Store) LookupCatalog(ctx context.Context, value string) ([]CatalogMatch, error) {
	var out []CatalogMatch
	err := s.each(ctx, `
SELECT c.adapter_id, c.url, c.external_id, c.number, c.doc_type, c.title, c.disposition, c.listed_date, c.source_record_id, c.seen_at,
       COALESCE((SELECT d.id FROM document d WHERE d.adapter_id = c.adapter_id AND d.external_id = c.external_id AND c.external_id <> ''), 0)
FROM document_catalog c WHERE c.external_id = ? OR c.number = ? ORDER BY c.id`, []any{value, value}, func(r *sql.Rows) error {
		var m CatalogMatch
		var listed, seen string
		if err := r.Scan(&m.Entry.AdapterID, &m.Entry.URL, &m.Entry.ExternalID, &m.Entry.Number, &m.Entry.DocType, &m.Entry.Title,
			&m.Entry.Disposition, &listed, &m.Entry.SourceRecordID, &seen, &m.DocumentID); err != nil {
			return err
		}
		m.Entry.ListedDate, m.Entry.SeenAt = dateOf(listed), timeOf(seen)
		out = append(out, m)
		return nil
	})
	return out, err
}

// CatalogSummary describes the catalog's coverage.
type CatalogSummary struct {
	Entries  int
	Fetched  int // entries whose document page is stored
	Earliest model.Date
	Latest   model.Date
}

// CatalogSummary counts catalog rows and how many have been fetched.
func (s *Store) CatalogSummary(ctx context.Context) (CatalogSummary, error) {
	var c CatalogSummary
	var lo, hi string
	err := s.db.QueryRowContext(ctx, `
SELECT count(*),
       COALESCE(SUM(EXISTS (SELECT 1 FROM document d WHERE d.adapter_id = c.adapter_id AND d.external_id = c.external_id AND c.external_id <> '')), 0),
       COALESCE(MIN(NULLIF(listed_date, '')), ''), COALESCE(MAX(NULLIF(listed_date, '')), '')
FROM document_catalog c`).Scan(&c.Entries, &c.Fetched, &lo, &hi)
	c.Earliest, c.Latest = dateOf(lo), dateOf(hi)
	return c, err
}
