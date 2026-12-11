package store

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/mpKness/civic/internal/model"
)

// SaveAgenda stores one agenda page: a meeting row per session and its
// items, replacing what an earlier parse of the same page stored. Each
// session's Meeting.BodyID must be set. A parse of an older fetch than the
// one stored is ignored, so reparsing can't roll an agenda back.
func (s *Store) SaveAgenda(ctx context.Context, g *model.AgendaGraph) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		var rec model.ID
		for _, sess := range g.Sessions {
			rec = max(rec, sess.Meeting.SourceRecordID)
		}
		var newest sql.NullInt64
		if err := tx.QueryRowContext(ctx, `SELECT MAX(source_record_id) FROM agenda_item WHERE agenda_url = ?`, g.URL).Scan(&newest); err != nil {
			return err
		}
		if newest.Valid && newest.Int64 > rec {
			return nil
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM agenda_item WHERE agenda_url = ?`, g.URL); err != nil {
			return err
		}
		var keep []any
		for i := range g.Sessions {
			sess := &g.Sessions[i]
			m := &sess.Meeting
			if m.BodyID == 0 || m.Date.IsZero() {
				return fmt.Errorf("agenda %s: session without body or date", g.URL)
			}
			err := tx.QueryRowContext(ctx, `
				INSERT INTO meeting(body_id, date, starts_at, kind, agenda_url, external_id, source_record_id, status)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?)
				ON CONFLICT(body_id, date, external_id) DO UPDATE SET
					starts_at = excluded.starts_at, agenda_url = excluded.agenda_url,
					source_record_id = excluded.source_record_id, status = excluded.status
				RETURNING id`,
				m.BodyID, m.Date.String(), timeStr(m.StartsAt), m.Kind, m.AgendaURL, m.ExternalID, nullID(m.SourceRecordID), sess.Status).Scan(&m.ID)
			if err != nil {
				return fmt.Errorf("upsert meeting: %w", err)
			}
			keep = append(keep, m.ID)
			for j := range sess.Items {
				it := &sess.Items[j]
				it.MeetingID = m.ID
				err := tx.QueryRowContext(ctx, `
					INSERT INTO agenda_item(meeting_id, agenda_url, external_id, seq, number, section, document_url, document_number,
						title, doc_type, time_requested, note, disposition, source_record_id)
					VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?) RETURNING id`,
					it.MeetingID, g.URL, it.ExternalID, it.Seq, it.Number, it.Section, it.DocumentURL, it.DocumentNumber,
					it.Title, it.DocType, it.TimeRequested, it.Note, it.Disposition, it.SourceRecordID).Scan(&it.ID)
				if err != nil {
					return fmt.Errorf("insert agenda item: %w", err)
				}
			}
		}
		// A session dropped from the agenda (or moved to another day) leaves
		// a meeting row behind; remove it unless a document history uses it.
		q := `DELETE FROM meeting WHERE agenda_url = ? AND external_id <> ''
			AND NOT EXISTS (SELECT 1 FROM document_event e WHERE e.meeting_id = meeting.id)
			AND NOT EXISTS (SELECT 1 FROM agenda_item a WHERE a.meeting_id = meeting.id)`
		args := []any{g.URL}
		if len(keep) > 0 {
			q += ` AND id NOT IN (?` + strings.Repeat(`, ?`, len(keep)-1) + `)`
			args = append(args, keep...)
		}
		_, err := tx.ExecContext(ctx, q, args...)
		return err
	})
}

// AgendaEntry is an agenda item with its session and, when its page has
// been fetched, its stored document.
type AgendaEntry struct {
	Item          model.AgendaItem
	StartsAt      time.Time
	SessionStatus string
	DocumentID    model.ID // 0 if the document's page hasn't been fetched
	DocExternalID string
}

// MeetingAgenda returns a body's agenda items on a date, in agenda order.
func (s *Store) MeetingAgenda(ctx context.Context, date model.Date, bodyID model.ID) ([]AgendaEntry, error) {
	var out []AgendaEntry
	err := s.each(ctx, `
		SELECT x.*, COALESCE(d.id, 0), COALESCE(d.external_id, '') FROM (
			SELECT a.id, a.meeting_id, a.agenda_url, a.external_id, a.seq, a.number, a.section, a.document_url, a.document_number,
				a.title, a.doc_type, a.time_requested, a.note, a.disposition, a.source_record_id, m.starts_at, m.status,
				COALESCE(
					(SELECT d2.id FROM document d2 WHERE a.document_number <> '' AND d2.external_id = a.document_number LIMIT 1),
					(SELECT d2.id FROM document d2 WHERE a.document_url <> '' AND d2.canonical_url = a.document_url LIMIT 1)) AS doc_id
			FROM agenda_item a JOIN meeting m ON m.id = a.meeting_id
			WHERE m.date = ? AND m.body_id = ?
		) x LEFT JOIN document d ON d.id = x.doc_id
		ORDER BY x.starts_at, x.agenda_url, x.seq`, []any{date.String(), bodyID}, func(r *sql.Rows) error {
		var e AgendaEntry
		var starts string
		it := &e.Item
		if err := r.Scan(&it.ID, &it.MeetingID, &it.AgendaURL, &it.ExternalID, &it.Seq, &it.Number, &it.Section, &it.DocumentURL,
			&it.DocumentNumber, &it.Title, &it.DocType, &it.TimeRequested, &it.Note, &it.Disposition, &it.SourceRecordID,
			&starts, &e.SessionStatus, new(sql.NullInt64), &e.DocumentID, &e.DocExternalID); err != nil {
			return err
		}
		e.StartsAt = timeOf(starts)
		out = append(out, e)
		return nil
	})
	return out, err
}
