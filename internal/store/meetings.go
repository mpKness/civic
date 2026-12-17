package store

import (
	"context"
	"database/sql"
	"strings"
	"time"

	"github.com/mpKness/civic/internal/model"
)

// A meeting is identified publicly by its date and body. Sources may
// record several meeting rows for one body on one day (for example with
// different external IDs); they are shown together.

// MeetingFilter narrows ListMeetings. Zero values mean "any".
type MeetingFilter struct {
	Since, Until model.Date
	Body         string // body slug
	// JurisdictionID keeps one government's meetings, committees included.
	JurisdictionID model.ID
	Limit          int // default 50
	Offset         int
	Ascending      bool // oldest first, e.g. for upcoming meetings
}

// MeetingSummary is one body's meeting on one date.
type MeetingSummary struct {
	Date           model.Date
	BodyID         model.ID
	BodyName       string
	BodySlug       string
	JurisdictionID model.ID
	AgendaURL      string
	Items          int // documents heard
	RollCalls      int
	// From the agenda, when it has been fetched.
	AgendaItems int       // items listed, documents or not
	StartsAt    time.Time // first session's start; zero if unknown
	Status      string    // last session's status as the source gives it
}

const meetingSelect = `
	SELECT m.date, b.id, b.name, b.slug, b.jurisdiction_id,
		COALESCE(MAX(NULLIF(m.agenda_url, '')), ''),
		(SELECT count(DISTINCT e.document_id) FROM document_event e JOIN meeting m2 ON m2.id = e.meeting_id
			WHERE m2.body_id = b.id AND m2.date = m.date),
		(SELECT count(*) FROM roll_call rc JOIN document_event e ON e.id = rc.event_id JOIN meeting m2 ON m2.id = e.meeting_id
			WHERE m2.body_id = b.id AND m2.date = m.date),
		(SELECT count(*) FROM agenda_item a JOIN meeting m2 ON m2.id = a.meeting_id
			WHERE m2.body_id = b.id AND m2.date = m.date),
		COALESCE(MIN(NULLIF(m.starts_at, '')), ''),
		COALESCE((SELECT m2.status FROM meeting m2 WHERE m2.body_id = b.id AND m2.date = m.date AND m2.status <> ''
			ORDER BY m2.starts_at DESC LIMIT 1), '')
	FROM meeting m JOIN body b ON b.id = m.body_id`

func scanMeeting(r interface{ Scan(...any) error }) (MeetingSummary, error) {
	var m MeetingSummary
	var date, starts string
	err := r.Scan(&date, &m.BodyID, &m.BodyName, &m.BodySlug, &m.JurisdictionID, &m.AgendaURL, &m.Items, &m.RollCalls,
		&m.AgendaItems, &starts, &m.Status)
	m.Date, m.StartsAt = dateOf(date), timeOf(starts)
	return m, err
}

// ListMeetings returns meetings newest first, and whether more rows follow.
func (s *Store) ListMeetings(ctx context.Context, f MeetingFilter) ([]MeetingSummary, bool, error) {
	if f.Limit <= 0 {
		f.Limit = 50
	}
	var where []string
	var args []any
	if !f.Since.IsZero() {
		where = append(where, `m.date >= ?`)
		args = append(args, f.Since.String())
	}
	if !f.Until.IsZero() {
		where = append(where, `m.date <= ?`)
		args = append(args, f.Until.String())
	}
	if f.Body != "" {
		where = append(where, `b.slug = ?`)
		args = append(args, f.Body)
	}
	if f.JurisdictionID != 0 {
		where = append(where, `b.jurisdiction_id = ?`)
		args = append(args, f.JurisdictionID)
	}
	q := meetingSelect
	if len(where) > 0 {
		q += " WHERE " + strings.Join(where, " AND ")
	}
	order := "m.date DESC, b.parent_id IS NOT NULL, b.name"
	if f.Ascending {
		order = "m.date, MIN(NULLIF(m.starts_at, '')), b.parent_id IS NOT NULL, b.name"
	}
	q += ` GROUP BY m.date, b.id ORDER BY ` + order + ` LIMIT ? OFFSET ?`
	args = append(args, f.Limit+1, f.Offset)
	var out []MeetingSummary
	err := s.each(ctx, q, args, func(r *sql.Rows) error {
		m, err := scanMeeting(r)
		out = append(out, m)
		return err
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

// MeetingBodies lists the bodies that have meetings, for filter menus;
// jurisdictionID 0 means every jurisdiction.
func (s *Store) MeetingBodies(ctx context.Context, jurisdictionID model.ID) ([]model.Body, error) {
	var out []model.Body
	err := s.each(ctx, `SELECT DISTINCT b.id, b.slug, b.name, b.kind FROM body b JOIN meeting m ON m.body_id = b.id
		WHERE ? = 0 OR b.jurisdiction_id = ?
		ORDER BY b.parent_id IS NOT NULL, b.name`, []any{jurisdictionID, jurisdictionID}, func(r *sql.Rows) error {
		var b model.Body
		if err := r.Scan(&b.ID, &b.Slug, &b.Name, &b.Kind); err != nil {
			return err
		}
		out = append(out, b)
		return nil
	})
	return out, err
}

// Meeting returns one body's meeting on a date.
func (s *Store) Meeting(ctx context.Context, date model.Date, bodySlug string) (MeetingSummary, error) {
	rows, _, err := s.ListMeetings(ctx, MeetingFilter{Since: date, Until: date, Body: bodySlug, Limit: 1})
	if err != nil {
		return MeetingSummary{}, err
	}
	if len(rows) == 0 {
		return MeetingSummary{}, ErrNotFound
	}
	return rows[0], nil
}

// MeetingItem is one document's appearance at a meeting.
type MeetingItem struct {
	DocumentID model.ID
	EventID    model.ID
	AgendaKind string
}

// MeetingItems returns the document events heard at a meeting.
func (s *Store) MeetingItems(ctx context.Context, date model.Date, bodyID model.ID) ([]MeetingItem, error) {
	var out []MeetingItem
	err := s.each(ctx, `
		SELECT e.document_id, e.id, e.agenda_kind
		FROM document_event e JOIN meeting m ON m.id = e.meeting_id
		JOIN document d ON d.id = e.document_id
		WHERE m.date = ? AND m.body_id = ?
		ORDER BY d.external_id, e.seq`, []any{date.String(), bodyID}, func(r *sql.Rows) error {
		var it MeetingItem
		if err := r.Scan(&it.DocumentID, &it.EventID, &it.AgendaKind); err != nil {
			return err
		}
		out = append(out, it)
		return nil
	})
	return out, err
}
