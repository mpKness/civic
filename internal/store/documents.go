package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/mpKness/civic/internal/model"
)

// SaveDocument writes a document and everything parsed with it in one
// transaction. The document row is upserted by (adapter_id, external_id) so
// its ID, and therefore its issue links, survive a re-parse; all child facts
// (identifiers, events, motions, roll calls, votes, amendments, files) are
// replaced. Downloaded-file pointers are carried over by URL.
//
// Bodies, meetings' BodyID and person IDs must already be resolved.
func (s *Store) SaveDocument(ctx context.Context, g *model.DocumentGraph) error {
	d := &g.Document
	if d.AdapterID == "" || d.ExternalID == "" || d.JurisdictionID == 0 || d.SourceRecordID == 0 {
		return fmt.Errorf("save document: adapter, external id, jurisdiction and source record are required")
	}
	return s.tx(ctx, func(tx *sql.Tx) error {
		err := tx.QueryRowContext(ctx, `
			INSERT INTO document(jurisdiction_id, adapter_id, external_id, doc_type, title, short_title, status, status_raw,
				amended_by_body, introduced_by_text, introduced_by_person_id, department, final_action_date, effective_date,
				canonical_url, source_record_id, summary)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT(adapter_id, external_id) DO UPDATE SET
				jurisdiction_id = excluded.jurisdiction_id, doc_type = excluded.doc_type, title = excluded.title,
				short_title = excluded.short_title, status = excluded.status, status_raw = excluded.status_raw,
				amended_by_body = excluded.amended_by_body, introduced_by_text = excluded.introduced_by_text,
				introduced_by_person_id = excluded.introduced_by_person_id, department = excluded.department,
				final_action_date = excluded.final_action_date, effective_date = excluded.effective_date,
				canonical_url = excluded.canonical_url, source_record_id = excluded.source_record_id,
				summary = excluded.summary
			RETURNING id`,
			d.JurisdictionID, d.AdapterID, d.ExternalID, d.DocType, d.Title, d.ShortTitle, string(d.Status), d.StatusRaw,
			boolInt(d.AmendedByBody), d.IntroducedByText, nullID(d.IntroducedByPersonID), d.Department,
			d.FinalActionDate.String(), d.EffectiveDate.String(), d.CanonicalURL, d.SourceRecordID, d.Summary).Scan(&d.ID)
		if err != nil {
			return fmt.Errorf("upsert document: %w", err)
		}
		if err := indexDocument(ctx, tx, g); err != nil {
			return err
		}

		fetched := map[string]model.ID{}
		rows, err := tx.QueryContext(ctx, `SELECT url, fetched_record_id FROM document_file WHERE document_id = ? AND fetched_record_id IS NOT NULL`, d.ID)
		if err != nil {
			return err
		}
		for rows.Next() {
			var u string
			var id model.ID
			if err := rows.Scan(&u, &id); err != nil {
				rows.Close()
				return err
			}
			fetched[u] = id
		}
		rows.Close()

		for _, q := range []string{
			`DELETE FROM document_identifier WHERE document_id = ?`,
			`DELETE FROM document_event WHERE document_id = ?`, // cascades to motions, roll calls, votes
			`DELETE FROM amendment WHERE document_id = ?`,
			`DELETE FROM document_file WHERE document_id = ?`,
			`DELETE FROM document_reference WHERE document_id = ?`,
			`DELETE FROM document_place WHERE document_id = ?`,
		} {
			if _, err := tx.ExecContext(ctx, q, d.ID); err != nil {
				return err
			}
		}

		for i := range g.Identifiers {
			id := &g.Identifiers[i]
			id.DocumentID = d.ID
			if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO document_identifier(document_id, scheme, value) VALUES (?, ?, ?)`,
				d.ID, id.Scheme, id.Value); err != nil {
				return err
			}
		}

		for i := range g.References {
			r := &g.References[i]
			r.DocumentID = d.ID
			if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO document_reference(document_id, kind, value, context, source_record_id) VALUES (?, ?, ?, ?, ?)`,
				d.ID, r.Kind, r.Value, r.Context, src(r.SourceRecordID, d)); err != nil {
				return err
			}
		}

		for i := range g.Places {
			p := &g.Places[i]
			p.DocumentID = d.ID
			if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO document_place(document_id, kind, value, text, context, in_title, source_record_id) VALUES (?, ?, ?, ?, ?, ?, ?)`,
				d.ID, p.Kind, p.Value, p.Text, p.Context, boolInt(p.InTitle), src(p.SourceRecordID, d)); err != nil {
				return err
			}
		}

		amendByLabel := map[string]model.ID{}
		for i := range g.Amendments {
			a := &g.Amendments[i]
			a.DocumentID = d.ID
			if err := tx.QueryRowContext(ctx, `
				INSERT INTO amendment(document_id, label, status, status_raw, offered_on, file_url, title_raw, source_record_id)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?) RETURNING id`,
				d.ID, a.Label, a.Status, a.StatusRaw, a.OfferedOn.String(), a.FileURL, a.TitleRaw, src(a.SourceRecordID, d)).Scan(&a.ID); err != nil {
				return err
			}
			if a.Label != "" {
				amendByLabel[a.Label] = a.ID
			}
		}

		for i := range g.Files {
			f := &g.Files[i]
			f.DocumentID = d.ID
			if f.FetchedRecordID == 0 {
				f.FetchedRecordID = fetched[f.URL]
			}
			if err := tx.QueryRowContext(ctx, `
				INSERT INTO document_file(document_id, kind, label, url, size_text, fetched_record_id, source_record_id)
				VALUES (?, ?, ?, ?, ?, ?, ?) RETURNING id`,
				d.ID, string(f.Kind), f.Label, f.URL, f.SizeText, nullID(f.FetchedRecordID), src(f.SourceRecordID, d)).Scan(&f.ID); err != nil {
				return err
			}
		}

		for i := range g.Events {
			if err := saveEvent(ctx, tx, d, &g.Events[i], i, amendByLabel); err != nil {
				return fmt.Errorf("event %d: %w", i, err)
			}
		}
		return nil
	})
}

// src defaults a fact's source record to the document's.
func src(id model.ID, d *model.Document) model.ID {
	if id != 0 {
		return id
	}
	return d.SourceRecordID
}

func saveEvent(ctx context.Context, tx *sql.Tx, d *model.Document, eg *model.EventGraph, idx int, amendByLabel map[string]model.ID) error {
	e := &eg.Event
	e.DocumentID = d.ID
	if e.Seq == 0 {
		e.Seq = idx + 1
	}
	if m := eg.Meeting; m != nil && m.BodyID != 0 && !m.Date.IsZero() {
		err := tx.QueryRowContext(ctx, `
			INSERT INTO meeting(body_id, date, starts_at, kind, agenda_url, external_id, source_record_id)
			VALUES (?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT(body_id, date, external_id) DO UPDATE SET
				starts_at = CASE WHEN excluded.starts_at = '' THEN meeting.starts_at ELSE excluded.starts_at END,
				kind = CASE WHEN excluded.kind = '' THEN meeting.kind ELSE excluded.kind END,
				agenda_url = CASE WHEN excluded.agenda_url = '' THEN meeting.agenda_url ELSE excluded.agenda_url END
			RETURNING id`,
			m.BodyID, m.Date.String(), timeStr(m.StartsAt), m.Kind, m.AgendaURL, m.ExternalID, nullID(src(m.SourceRecordID, d))).Scan(&m.ID)
		if err != nil {
			return fmt.Errorf("upsert meeting: %w", err)
		}
		e.MeetingID = m.ID
	}
	err := tx.QueryRowContext(ctx, `
		INSERT INTO document_event(document_id, meeting_id, body_id, occurred_on, seq, agenda_item_ref, agenda_kind,
			action, amended_action, action_raw, notes_raw, source_record_id)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?) RETURNING id`,
		d.ID, nullID(e.MeetingID), nullID(e.BodyID), e.OccurredOn.String(), e.Seq, e.AgendaItemRef, e.AgendaKind,
		string(e.Action), boolInt(e.AmendedAction), e.ActionRaw, e.NotesRaw, src(e.SourceRecordID, d)).Scan(&e.ID)
	if err != nil {
		return err
	}

	for i := range eg.Motions {
		m := &eg.Motions[i]
		m.EventID = e.ID
		if m.Seq == 0 {
			m.Seq = i + 1
		}
		if m.AmendmentID == 0 && m.AmendmentLabel != "" {
			m.AmendmentID = amendByLabel[m.AmendmentLabel]
		}
		if err := tx.QueryRowContext(ctx, `
			INSERT INTO motion(event_id, seq, kind, text_raw, amendment_label, amendment_id, mover_name_raw, mover_person_id,
				seconder_name_raw, seconder_person_id, result, source_record_id)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?) RETURNING id`,
			e.ID, m.Seq, m.Kind, m.TextRaw, m.AmendmentLabel, nullID(m.AmendmentID), m.MoverNameRaw, nullID(m.MoverPersonID),
			m.SeconderNameRaw, nullID(m.SeconderPersonID), string(m.Result), src(m.SourceRecordID, d)).Scan(&m.ID); err != nil {
			return fmt.Errorf("motion %d: %w", i, err)
		}
	}

	for i := range eg.RollCalls {
		rg := &eg.RollCalls[i]
		rc := &rg.RollCall
		rc.EventID = e.ID
		if rc.Seq == 0 {
			rc.Seq = i + 1
		}
		rc.MotionID = 0
		if rg.MotionIndex >= 0 && rg.MotionIndex < len(eg.Motions) {
			rc.MotionID = eg.Motions[rg.MotionIndex].ID
		}
		if err := tx.QueryRowContext(ctx, `
			INSERT INTO roll_call(event_id, motion_id, seq, question_raw, result, source_record_id)
			VALUES (?, ?, ?, ?, ?, ?) RETURNING id`,
			e.ID, nullID(rc.MotionID), rc.Seq, rc.QuestionRaw, string(rc.Result), src(rc.SourceRecordID, d)).Scan(&rc.ID); err != nil {
			return fmt.Errorf("roll call %d: %w", i, err)
		}
		for j := range rg.Votes {
			v := &rg.Votes[j]
			v.RollCallID = rc.ID
			if _, err := tx.ExecContext(ctx, `
				INSERT INTO vote(roll_call_id, person_id, name_raw, value, value_raw, source_record_id) VALUES (?, ?, ?, ?, ?, ?)`,
				rc.ID, nullID(v.PersonID), v.NameRaw, string(v.Value), v.ValueRaw, src(v.SourceRecordID, d)); err != nil {
				return fmt.Errorf("vote %d/%d: %w", i, j, err)
			}
		}
	}
	return nil
}

// FindDocuments returns the IDs of documents whose external ID or any
// identifier equals key (e.g. "2026-312" or "192251").
func (s *Store) FindDocuments(ctx context.Context, key string) ([]model.ID, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id FROM document WHERE external_id = ?
		UNION
		SELECT document_id FROM document_identifier WHERE value = ?
		ORDER BY 1`, key, key)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []model.ID
	for rows.Next() {
		var id model.ID
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// LoadDocument loads a document and its full graph.
func (s *Store) LoadDocument(ctx context.Context, id model.ID) (*model.DocumentGraph, error) {
	g := &model.DocumentGraph{}
	d := &g.Document
	var status string
	var amended int
	var introBy sql.NullInt64
	var final, eff string
	err := s.db.QueryRowContext(ctx, `
		SELECT id, jurisdiction_id, adapter_id, external_id, doc_type, title, short_title, status, status_raw, amended_by_body,
			introduced_by_text, introduced_by_person_id, department, final_action_date, effective_date, canonical_url, source_record_id, summary
		FROM document WHERE id = ?`, id).Scan(&d.ID, &d.JurisdictionID, &d.AdapterID, &d.ExternalID, &d.DocType, &d.Title,
		&d.ShortTitle, &status, &d.StatusRaw, &amended, &d.IntroducedByText, &introBy, &d.Department, &final, &eff,
		&d.CanonicalURL, &d.SourceRecordID, &d.Summary)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	d.Status, d.AmendedByBody, d.IntroducedByPersonID = model.DocumentStatus(status), amended == 1, idOf(introBy)
	d.FinalActionDate, d.EffectiveDate = dateOf(final), dateOf(eff)

	if err := s.each(ctx, `SELECT scheme, value FROM document_identifier WHERE document_id = ? ORDER BY rowid`, []any{id}, func(r *sql.Rows) error {
		x := model.DocumentIdentifier{DocumentID: id}
		if err := r.Scan(&x.Scheme, &x.Value); err != nil {
			return err
		}
		g.Identifiers = append(g.Identifiers, x)
		return nil
	}); err != nil {
		return nil, err
	}

	if err := s.each(ctx, `SELECT kind, value, context, source_record_id FROM document_reference WHERE document_id = ? ORDER BY id`, []any{id}, func(r *sql.Rows) error {
		x := model.Reference{DocumentID: id}
		if err := r.Scan(&x.Kind, &x.Value, &x.Context, &x.SourceRecordID); err != nil {
			return err
		}
		g.References = append(g.References, x)
		return nil
	}); err != nil {
		return nil, err
	}

	if err := s.each(ctx, `SELECT kind, value, text, context, in_title, source_record_id FROM document_place WHERE document_id = ? ORDER BY id`, []any{id}, func(r *sql.Rows) error {
		x := model.Place{DocumentID: id}
		var inTitle int
		if err := r.Scan(&x.Kind, &x.Value, &x.Text, &x.Context, &inTitle, &x.SourceRecordID); err != nil {
			return err
		}
		x.InTitle = inTitle == 1
		g.Places = append(g.Places, x)
		return nil
	}); err != nil {
		return nil, err
	}

	if err := s.each(ctx, `SELECT id, label, status, status_raw, offered_on, file_url, title_raw, source_record_id FROM amendment WHERE document_id = ? ORDER BY id`, []any{id}, func(r *sql.Rows) error {
		a := model.Amendment{DocumentID: id}
		var on string
		if err := r.Scan(&a.ID, &a.Label, &a.Status, &a.StatusRaw, &on, &a.FileURL, &a.TitleRaw, &a.SourceRecordID); err != nil {
			return err
		}
		a.OfferedOn = dateOf(on)
		g.Amendments = append(g.Amendments, a)
		return nil
	}); err != nil {
		return nil, err
	}

	if err := s.each(ctx, `SELECT id, kind, label, url, size_text, fetched_record_id, source_record_id FROM document_file WHERE document_id = ? ORDER BY id`, []any{id}, func(r *sql.Rows) error {
		f := model.DocumentFile{DocumentID: id}
		var kind string
		var fetched sql.NullInt64
		if err := r.Scan(&f.ID, &kind, &f.Label, &f.URL, &f.SizeText, &fetched, &f.SourceRecordID); err != nil {
			return err
		}
		f.Kind, f.FetchedRecordID = model.FileKind(kind), idOf(fetched)
		g.Files = append(g.Files, f)
		return nil
	}); err != nil {
		return nil, err
	}

	if err := s.each(ctx, `
		SELECT e.id, e.meeting_id, e.body_id, e.occurred_on, e.seq, e.agenda_item_ref, e.agenda_kind, e.action, e.amended_action,
			e.action_raw, e.notes_raw, e.source_record_id, COALESCE(b.name, ''),
			m.id, m.body_id, m.date, m.starts_at, m.kind, m.agenda_url, m.external_id
		FROM document_event e
		LEFT JOIN body b ON b.id = e.body_id
		LEFT JOIN meeting m ON m.id = e.meeting_id
		WHERE e.document_id = ? ORDER BY e.seq`, []any{id}, func(r *sql.Rows) error {
		var eg model.EventGraph
		e := &eg.Event
		e.DocumentID = id
		var meeting, body sql.NullInt64
		var on, action string
		var amended int
		var mID, mBody sql.NullInt64
		var mDate, mStarts, mKind, mAgenda, mExt sql.NullString
		if err := r.Scan(&e.ID, &meeting, &body, &on, &e.Seq, &e.AgendaItemRef, &e.AgendaKind, &action, &amended,
			&e.ActionRaw, &e.NotesRaw, &e.SourceRecordID, &eg.BodyName,
			&mID, &mBody, &mDate, &mStarts, &mKind, &mAgenda, &mExt); err != nil {
			return err
		}
		e.MeetingID, e.BodyID, e.OccurredOn = idOf(meeting), idOf(body), dateOf(on)
		e.Action, e.AmendedAction = model.EventAction(action), amended == 1
		if mID.Valid {
			eg.Meeting = &model.Meeting{ID: mID.Int64, BodyID: idOf(mBody), Date: dateOf(mDate.String),
				StartsAt: timeOf(mStarts.String), Kind: mKind.String, AgendaURL: mAgenda.String, ExternalID: mExt.String}
		}
		g.Events = append(g.Events, eg)
		return nil
	}); err != nil {
		return nil, err
	}

	for i := range g.Events {
		if err := s.loadEventChildren(ctx, &g.Events[i]); err != nil {
			return nil, err
		}
	}
	return g, nil
}

func (s *Store) loadEventChildren(ctx context.Context, eg *model.EventGraph) error {
	eventID := eg.Event.ID
	motionIdx := map[model.ID]int{}
	err := s.each(ctx, `
		SELECT id, seq, kind, text_raw, amendment_label, amendment_id, mover_name_raw, mover_person_id,
			seconder_name_raw, seconder_person_id, result, source_record_id
		FROM motion WHERE event_id = ? ORDER BY seq`, []any{eventID}, func(r *sql.Rows) error {
		m := model.Motion{EventID: eventID}
		var amend, mover, seconder sql.NullInt64
		var result string
		if err := r.Scan(&m.ID, &m.Seq, &m.Kind, &m.TextRaw, &m.AmendmentLabel, &amend, &m.MoverNameRaw, &mover,
			&m.SeconderNameRaw, &seconder, &result, &m.SourceRecordID); err != nil {
			return err
		}
		m.AmendmentID, m.MoverPersonID, m.SeconderPersonID = idOf(amend), idOf(mover), idOf(seconder)
		m.Result = model.MotionResult(result)
		motionIdx[m.ID] = len(eg.Motions)
		eg.Motions = append(eg.Motions, m)
		return nil
	})
	if err != nil {
		return err
	}
	err = s.each(ctx, `SELECT id, motion_id, seq, question_raw, result, source_record_id FROM roll_call WHERE event_id = ? ORDER BY seq`,
		[]any{eventID}, func(r *sql.Rows) error {
			rg := model.RollCallGraph{MotionIndex: -1}
			rc := &rg.RollCall
			rc.EventID = eventID
			var motion sql.NullInt64
			var result string
			if err := r.Scan(&rc.ID, &motion, &rc.Seq, &rc.QuestionRaw, &result, &rc.SourceRecordID); err != nil {
				return err
			}
			rc.MotionID, rc.Result = idOf(motion), model.MotionResult(result)
			if idx, ok := motionIdx[rc.MotionID]; ok {
				rg.MotionIndex = idx
			}
			eg.RollCalls = append(eg.RollCalls, rg)
			return nil
		})
	if err != nil {
		return err
	}
	for i := range eg.RollCalls {
		rg := &eg.RollCalls[i]
		err := s.each(ctx, `SELECT person_id, name_raw, value, value_raw, source_record_id FROM vote WHERE roll_call_id = ? ORDER BY rowid`,
			[]any{rg.RollCall.ID}, func(r *sql.Rows) error {
				v := model.Vote{RollCallID: rg.RollCall.ID}
				var person sql.NullInt64
				var value string
				if err := r.Scan(&person, &v.NameRaw, &value, &v.ValueRaw, &v.SourceRecordID); err != nil {
					return err
				}
				v.PersonID, v.Value = idOf(person), model.VoteValue(value)
				rg.Votes = append(rg.Votes, v)
				return nil
			})
		if err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) each(ctx context.Context, q string, args []any, fn func(*sql.Rows) error) error {
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		if err := fn(rows); err != nil {
			return err
		}
	}
	return rows.Err()
}

// ReplaceTestimony replaces all testimony for a document that was parsed
// from source records with the given URL, then inserts items.
func (s *Store) ReplaceTestimony(ctx context.Context, docID model.ID, sourceURL string, items []model.Testimony) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `
			DELETE FROM testimony WHERE document_id = ? AND source_record_id IN
				(SELECT id FROM source_record WHERE url = ? OR final_url = ?)`, docID, sourceURL, sourceURL); err != nil {
			return err
		}
		for i := range items {
			t := &items[i]
			t.DocumentID = docID
			if err := tx.QueryRowContext(ctx, `
				INSERT INTO testimony(document_id, event_id, submitter_name, organization, submitter_kind, position, position_raw,
					comment, submitted_at, channel, external_id, classified_by, source_record_id)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?) RETURNING id`,
				docID, nullID(t.EventID), t.SubmitterName, t.Organization, string(t.SubmitterKind), string(t.Position),
				t.PositionRaw, t.Comment, timeStr(t.SubmittedAt), t.Channel, t.ExternalID, t.ClassifiedBy, t.SourceRecordID).Scan(&t.ID); err != nil {
				return err
			}
		}
		return nil
	})
}

// Testimony lists testimony for a document.
func (s *Store) Testimony(ctx context.Context, docID model.ID) ([]model.Testimony, error) {
	var out []model.Testimony
	err := s.each(ctx, `
		SELECT id, event_id, submitter_name, organization, submitter_kind, position, position_raw, comment, submitted_at,
			channel, external_id, classified_by, source_record_id
		FROM testimony WHERE document_id = ? ORDER BY submitted_at, id`, []any{docID}, func(r *sql.Rows) error {
		t := model.Testimony{DocumentID: docID}
		var event sql.NullInt64
		var kind, pos, at string
		if err := r.Scan(&t.ID, &event, &t.SubmitterName, &t.Organization, &kind, &pos, &t.PositionRaw, &t.Comment, &at,
			&t.Channel, &t.ExternalID, &t.ClassifiedBy, &t.SourceRecordID); err != nil {
			return err
		}
		t.EventID, t.SubmitterKind, t.Position, t.SubmittedAt = idOf(event), model.SubmitterKind(kind), model.Position(pos), timeOf(at)
		out = append(out, t)
		return nil
	})
	return out, err
}

// DocumentIDByExternal returns the document with the adapter's external ID.
func (s *Store) DocumentIDByExternal(ctx context.Context, adapterID, externalID string) (model.ID, error) {
	var id model.ID
	err := s.db.QueryRowContext(ctx, `SELECT id FROM document WHERE adapter_id = ? AND external_id = ?`, adapterID, externalID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrNotFound
	}
	return id, err
}

// DocumentIDByURL returns the adapter's document with the given canonical URL.
func (s *Store) DocumentIDByURL(ctx context.Context, adapterID, canonicalURL string) (model.ID, error) {
	var id model.ID
	err := s.db.QueryRowContext(ctx, `SELECT id FROM document WHERE adapter_id = ? AND canonical_url = ?`, adapterID, canonicalURL).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrNotFound
	}
	return id, err
}
