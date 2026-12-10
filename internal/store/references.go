package store

import (
	"context"
	"database/sql"

	"github.com/mpKness/civic/internal/model"
)

// ResolvedReference is a reference with what it points at, if known.
type ResolvedReference struct {
	model.Reference
	// Target is the stored document whose identifiers include the value,
	// 0 if none. TargetExternalID is its document number.
	Target           model.ID
	TargetExternalID string
	// Listed is the catalog row for the value when no stored document
	// matches but the source lists one; nil otherwise.
	Listed *model.CatalogEntry
	// CitedBy counts the documents making the same reference. A value cited
	// by most documents is boilerplate, not a relation.
	CitedBy int
}

// Resolved reports whether the reference matched a stored or listed document.
func (r ResolvedReference) Resolved() bool { return r.Target != 0 || r.Listed != nil }

// documentKinds are reference kinds that name documents (as opposed to
// code chapters).
var documentKinds = map[string]bool{"ordinance": true, "resolution": true, "document": true}

// ResolveReferences returns a document's references with their targets.
func (s *Store) ResolveReferences(ctx context.Context, docID model.ID) ([]ResolvedReference, error) {
	var out []ResolvedReference
	err := s.each(ctx, `
SELECT r.kind, r.value, r.context, r.source_record_id,
       (SELECT count(DISTINCT r2.document_id) FROM document_reference r2 WHERE r2.kind = r.kind AND r2.value = r.value),
       COALESCE((SELECT d.id FROM document_identifier i JOIN document d ON d.id = i.document_id
                 WHERE i.value = r.value AND d.id <> r.document_id ORDER BY d.id LIMIT 1), 0)
FROM document_reference r WHERE r.document_id = ? ORDER BY r.id`, []any{docID}, func(rows *sql.Rows) error {
		x := ResolvedReference{Reference: model.Reference{DocumentID: docID}}
		if err := rows.Scan(&x.Kind, &x.Value, &x.Context, &x.SourceRecordID, &x.CitedBy, &x.Target); err != nil {
			return err
		}
		if !documentKinds[x.Kind] {
			x.Target = 0
		}
		out = append(out, x)
		return nil
	})
	if err != nil {
		return nil, err
	}
	for i := range out {
		x := &out[i]
		if !documentKinds[x.Kind] {
			continue
		}
		if x.Target != 0 {
			if err := s.db.QueryRowContext(ctx, `SELECT external_id FROM document WHERE id = ?`, x.Target).Scan(&x.TargetExternalID); err != nil {
				return nil, err
			}
			continue
		}
		m, err := s.LookupCatalog(ctx, x.Value)
		if err != nil {
			return nil, err
		}
		if len(m) > 0 {
			e := m[0].Entry
			x.Listed = &e
		}
	}
	return out, nil
}

// Citation is a reference made by another document.
type Citation struct {
	Reference  model.Reference
	ExternalID string // the citing document's number
	Title      string
}

// CitationsOf returns references in other documents whose value is one of
// this document's identifiers.
func (s *Store) CitationsOf(ctx context.Context, docID model.ID) ([]Citation, error) {
	var out []Citation
	err := s.each(ctx, `
SELECT r.document_id, r.kind, r.value, r.context, r.source_record_id, d.external_id, d.title
FROM document_reference r JOIN document d ON d.id = r.document_id
WHERE r.document_id <> ? AND r.kind IN ('ordinance', 'resolution', 'document')
  AND r.value IN (SELECT value FROM document_identifier WHERE document_id = ?)
ORDER BY d.external_id`, []any{docID, docID}, func(rows *sql.Rows) error {
		var c Citation
		if err := rows.Scan(&c.Reference.DocumentID, &c.Reference.Kind, &c.Reference.Value, &c.Reference.Context,
			&c.Reference.SourceRecordID, &c.ExternalID, &c.Title); err != nil {
			return err
		}
		out = append(out, c)
		return nil
	})
	return out, err
}
