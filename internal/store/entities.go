package store

import (
	"context"
	"database/sql"
	"errors"

	"github.com/mpKness/civic/internal/model"
)

// EnsureJurisdiction inserts or updates a jurisdiction by slug and sets j.ID.
func (s *Store) EnsureJurisdiction(ctx context.Context, j *model.Jurisdiction) error {
	return s.db.QueryRowContext(ctx, `
		INSERT INTO jurisdiction(slug, name, kind) VALUES (?, ?, ?)
		ON CONFLICT(slug) DO UPDATE SET name = excluded.name, kind = excluded.kind
		RETURNING id`, j.Slug, j.Name, j.Kind).Scan(&j.ID)
}

// EnsureBody inserts or updates a body by (jurisdiction, slug) and sets b.ID.
func (s *Store) EnsureBody(ctx context.Context, b *model.Body) error {
	return s.db.QueryRowContext(ctx, `
		INSERT INTO body(jurisdiction_id, parent_id, slug, name, kind) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(jurisdiction_id, slug) DO UPDATE SET
			name = excluded.name,
			kind = CASE WHEN excluded.kind = '' THEN body.kind ELSE excluded.kind END,
			parent_id = COALESCE(excluded.parent_id, body.parent_id)
		RETURNING id`, b.JurisdictionID, nullID(b.ParentID), b.Slug, b.Name, b.Kind).Scan(&b.ID)
}

// BodyByID loads a body.
func (s *Store) BodyByID(ctx context.Context, id model.ID) (model.Body, error) {
	var b model.Body
	var parent sql.NullInt64
	err := s.db.QueryRowContext(ctx, `SELECT id, jurisdiction_id, parent_id, slug, name, kind FROM body WHERE id = ?`, id).
		Scan(&b.ID, &b.JurisdictionID, &parent, &b.Slug, &b.Name, &b.Kind)
	if errors.Is(err, sql.ErrNoRows) {
		return b, ErrNotFound
	}
	b.ParentID = idOf(parent)
	return b, err
}

// EnsurePerson finds a person by exact display name or creates one, and sets p.ID.
func (s *Store) EnsurePerson(ctx context.Context, p *model.Person) error {
	err := s.db.QueryRowContext(ctx, `SELECT id FROM person WHERE display_name = ?`, p.DisplayName).Scan(&p.ID)
	if err == nil {
		_, err = s.db.ExecContext(ctx, `UPDATE person SET sort_name = ? WHERE id = ? AND ? <> ''`, p.SortName, p.ID, p.SortName)
		return err
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	return s.db.QueryRowContext(ctx, `INSERT INTO person(display_name, sort_name) VALUES (?, ?) RETURNING id`,
		p.DisplayName, p.SortName).Scan(&p.ID)
}

// PersonByID loads a person.
func (s *Store) PersonByID(ctx context.Context, id model.ID) (model.Person, error) {
	var p model.Person
	err := s.db.QueryRowContext(ctx, `SELECT id, display_name, sort_name FROM person WHERE id = ?`, id).
		Scan(&p.ID, &p.DisplayName, &p.SortName)
	if errors.Is(err, sql.ErrNoRows) {
		return p, ErrNotFound
	}
	return p, err
}

// AddAlias records an alias; it is a no-op if the same alias already exists.
func (s *Store) AddAlias(ctx context.Context, a model.PersonAlias) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO person_alias(person_id, body_id, alias, valid_from, valid_to) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT DO UPDATE SET valid_to = excluded.valid_to`,
		a.PersonID, a.BodyID, a.Alias, a.ValidFrom.String(), a.ValidTo.String())
	return err
}

// Aliases returns all aliases for a body.
func (s *Store) Aliases(ctx context.Context, bodyID model.ID) ([]model.PersonAlias, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT person_id, body_id, alias, valid_from, valid_to FROM person_alias WHERE body_id = ?`, bodyID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.PersonAlias
	for rows.Next() {
		var a model.PersonAlias
		var from, to string
		if err := rows.Scan(&a.PersonID, &a.BodyID, &a.Alias, &from, &to); err != nil {
			return nil, err
		}
		a.ValidFrom, a.ValidTo = dateOf(from), dateOf(to)
		out = append(out, a)
	}
	return out, rows.Err()
}

// AddMembership records a membership; it is a no-op if it already exists.
func (s *Store) AddMembership(ctx context.Context, m model.Membership) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO membership(person_id, body_id, role, district, start, "end") VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT DO UPDATE SET district = excluded.district, "end" = excluded."end"`,
		m.PersonID, m.BodyID, m.Role, m.District, m.Start.String(), m.End.String())
	return err
}

// InsertSourceRecord stores a fetch record and sets r.ID.
func (s *Store) InsertSourceRecord(ctx context.Context, r *model.SourceRecord) error {
	return s.db.QueryRowContext(ctx, `
		INSERT INTO source_record(url, final_url, fetched_at, http_status, content_type, sha256, size, etag, last_modified, adapter_id, page_kind)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?) RETURNING id`,
		r.URL, r.FinalURL, timeStr(r.FetchedAt), r.HTTPStatus, r.ContentType, r.SHA256, r.Size,
		r.ETag, r.LastModified, r.AdapterID, r.PageKind).Scan(&r.ID)
}

const sourceRecordCols = `id, url, final_url, fetched_at, http_status, content_type, sha256, size, etag, last_modified, adapter_id, page_kind`

func scanSourceRecord(row interface{ Scan(...any) error }) (model.SourceRecord, error) {
	var r model.SourceRecord
	var fetched string
	err := row.Scan(&r.ID, &r.URL, &r.FinalURL, &fetched, &r.HTTPStatus, &r.ContentType, &r.SHA256, &r.Size,
		&r.ETag, &r.LastModified, &r.AdapterID, &r.PageKind)
	if errors.Is(err, sql.ErrNoRows) {
		return r, ErrNotFound
	}
	r.FetchedAt = timeOf(fetched)
	return r, err
}

// LatestSourceRecord returns the most recent successful (2xx or 304) record fetched
// for url (matched against the requested or the final URL).
func (s *Store) LatestSourceRecord(ctx context.Context, url string) (model.SourceRecord, error) {
	return scanSourceRecord(s.db.QueryRowContext(ctx, `
		SELECT `+sourceRecordCols+` FROM source_record
		WHERE (url = ? OR final_url = ?) AND (http_status BETWEEN 200 AND 299 OR http_status = 304)
		ORDER BY fetched_at DESC, id DESC LIMIT 1`, url, url))
}

// SourceRecordByID loads a source record.
func (s *Store) SourceRecordByID(ctx context.Context, id model.ID) (model.SourceRecord, error) {
	return scanSourceRecord(s.db.QueryRowContext(ctx, `SELECT `+sourceRecordCols+` FROM source_record WHERE id = ?`, id))
}

// LatestSourceRecords returns, for each distinct URL, its latest successful
// record, optionally limited to one adapter. Used by reparse.
func (s *Store) LatestSourceRecords(ctx context.Context, adapterID string) ([]model.SourceRecord, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT `+sourceRecordCols+` FROM source_record r
		WHERE (http_status BETWEEN 200 AND 299 OR http_status = 304) AND (? = '' OR adapter_id = ?)
		  AND id = (SELECT id FROM source_record r2 WHERE r2.url = r.url AND (r2.http_status BETWEEN 200 AND 299 OR r2.http_status = 304)
		            ORDER BY fetched_at DESC, id DESC LIMIT 1)
		ORDER BY id`, adapterID, adapterID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.SourceRecord
	for rows.Next() {
		r, err := scanSourceRecord(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// InsertParseRun records a parse.
func (s *Store) InsertParseRun(ctx context.Context, p *model.ParseRun) error {
	return s.db.QueryRowContext(ctx, `
		INSERT INTO parse_run(source_record_id, adapter_id, parser_version, ran_at, error) VALUES (?, ?, ?, ?, ?) RETURNING id`,
		p.SourceRecordID, p.AdapterID, p.ParserVersion, timeStr(p.RanAt), p.Error).Scan(&p.ID)
}

// EnsureIssue inserts or updates an issue by slug and sets i.ID.
func (s *Store) EnsureIssue(ctx context.Context, i *model.Issue) error {
	return s.db.QueryRowContext(ctx, `
		INSERT INTO issue(slug, title, summary) VALUES (?, ?, ?)
		ON CONFLICT(slug) DO UPDATE SET title = excluded.title, summary = excluded.summary
		RETURNING id`, i.Slug, i.Title, i.Summary).Scan(&i.ID)
}

// LinkIssueDocument adds a document to an issue.
func (s *Store) LinkIssueDocument(ctx context.Context, l model.IssueDocument) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO issue_document(issue_id, document_id, relation_note) VALUES (?, ?, ?)
		ON CONFLICT DO UPDATE SET relation_note = excluded.relation_note`, l.IssueID, l.DocumentID, l.RelationNote)
	return err
}

// IssuesForDocument lists the approved issues a document belongs to.
func (s *Store) IssuesForDocument(ctx context.Context, docID model.ID) ([]model.Issue, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT i.id, i.slug, i.title, i.summary FROM issue i JOIN issue_document d ON d.issue_id = i.id
		WHERE d.document_id = ? AND i.status = 'approved' AND d.status = 'approved' ORDER BY i.title`, docID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.Issue
	for rows.Next() {
		var i model.Issue
		if err := rows.Scan(&i.ID, &i.Slug, &i.Title, &i.Summary); err != nil {
			return nil, err
		}
		out = append(out, i)
	}
	return out, rows.Err()
}
