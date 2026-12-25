package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/mpKness/civic/internal/model"
)

// Issue statuses (shared with issue memberships).
const (
	IssueSuggested = "suggested"
	IssueApproved  = "approved"
	IssueRejected  = "rejected"
)

// IssueMember is a document in an issue.
type IssueMember struct {
	DocumentID model.ID
	Number     string
	Title      string
	DocType    string
	Status     string // membership: approved, suggested (for an approved issue), rejected
	Evidence   string
	FirstDate  model.Date
	LastDate   model.Date
}

// IssueView is an issue with its documents.
type IssueView struct {
	model.Issue
	Status    string
	Origin    string
	Evidence  string
	Members   []IssueMember
	FirstDate model.Date
	LastDate  model.Date
}

// IssueState is what the issue suggester needs to know about existing issues.
type IssueState struct {
	Approved           map[model.ID][]model.ID // issue -> approved member documents
	RejectedSignatures map[string]bool
	RejectedMembers    map[[2]model.ID]bool // (issue, document)
}

// Signature is the sorted, comma-joined ids of a group of documents.
func Signature(ids []model.ID) string {
	s := append([]model.ID(nil), ids...)
	sort.Slice(s, func(i, j int) bool { return s[i] < s[j] })
	parts := make([]string, len(s))
	for i, id := range s {
		parts[i] = strconv.FormatInt(id, 10)
	}
	return strings.Join(parts, ",")
}

// LoadIssueState reads approved issues and rejected suggestions.
func (s *Store) LoadIssueState(ctx context.Context) (IssueState, error) {
	st := IssueState{Approved: map[model.ID][]model.ID{}, RejectedSignatures: map[string]bool{}, RejectedMembers: map[[2]model.ID]bool{}}
	if err := s.each(ctx, `SELECT i.id, d.document_id FROM issue i JOIN issue_document d ON d.issue_id = i.id
		WHERE i.status = 'approved' AND d.status = 'approved' ORDER BY i.id, d.document_id`, nil, func(r *sql.Rows) error {
		var i, d model.ID
		if err := r.Scan(&i, &d); err != nil {
			return err
		}
		st.Approved[i] = append(st.Approved[i], d)
		return nil
	}); err != nil {
		return st, err
	}
	if err := s.each(ctx, `SELECT signature FROM issue WHERE status = 'rejected' AND signature <> ''`, nil, func(r *sql.Rows) error {
		var sig string
		if err := r.Scan(&sig); err != nil {
			return err
		}
		st.RejectedSignatures[sig] = true
		return nil
	}); err != nil {
		return st, err
	}
	err := s.each(ctx, `SELECT issue_id, document_id FROM issue_document WHERE status = 'rejected'`, nil, func(r *sql.Rows) error {
		var i, d model.ID
		if err := r.Scan(&i, &d); err != nil {
			return err
		}
		st.RejectedMembers[[2]model.ID{i, d}] = true
		return nil
	})
	return st, err
}

// IssueSuggestion is a proposed new issue.
type IssueSuggestion struct {
	Title     string
	Documents []model.ID
	Evidence  string
}

// MemberSuggestion proposes adding a document to an approved issue.
type MemberSuggestion struct {
	IssueID    model.ID
	DocumentID model.ID
	Evidence   string
	SearchID   model.ID // the issue search that found it; 0 for links
}

// SyncIssueSuggestions records one run's suggestions. Suggested issues and
// memberships from earlier runs that this run doesn't repeat are removed;
// a suggested issue whose group is unchanged keeps its id (and any title a
// person gave it).
func (s *Store) SyncIssueSuggestions(ctx context.Context, issues []IssueSuggestion, members []MemberSuggestion) (added, removed int, err error) {
	err = s.tx(ctx, func(tx *sql.Tx) error {
		keep := map[string]bool{}
		for _, is := range issues {
			sig := Signature(is.Documents)
			keep[sig] = true
			var id model.ID
			err := tx.QueryRowContext(ctx, `SELECT id FROM issue WHERE signature = ? AND status IN ('suggested', 'rejected')`, sig).Scan(&id)
			switch {
			case err == nil:
				if _, err := tx.ExecContext(ctx, `UPDATE issue SET evidence = ? WHERE id = ? AND status = 'suggested'`, is.Evidence, id); err != nil {
					return err
				}
				continue
			case !errors.Is(err, sql.ErrNoRows):
				return err
			}
			slug, err := uniqueSlug(ctx, tx, is.Title)
			if err != nil {
				return err
			}
			if err := tx.QueryRowContext(ctx, `INSERT INTO issue (slug, title, status, origin, evidence, signature, created_at)
				VALUES (?, ?, 'suggested', 'suggested', ?, ?, ?) RETURNING id`, slug, is.Title, is.Evidence, sig, now()).Scan(&id); err != nil {
				return fmt.Errorf("suggest issue: %w", err)
			}
			for _, d := range is.Documents {
				if _, err := tx.ExecContext(ctx, `INSERT INTO issue_document (issue_id, document_id, status) VALUES (?, ?, 'suggested')`, id, d); err != nil {
					return err
				}
			}
			added++
		}
		// Drop stale suggested issues.
		var stale []model.ID
		if err := eachTx(ctx, tx, `SELECT id, signature FROM issue WHERE status = 'suggested'`, nil, func(r *sql.Rows) error {
			var id model.ID
			var sig string
			if err := r.Scan(&id, &sig); err != nil {
				return err
			}
			if !keep[sig] {
				stale = append(stale, id)
			}
			return nil
		}); err != nil {
			return err
		}
		for _, id := range stale {
			if _, err := tx.ExecContext(ctx, `DELETE FROM issue WHERE id = ?`, id); err != nil {
				return err
			}
			removed++
		}

		// Memberships suggested for approved issues.
		if _, err := tx.ExecContext(ctx, `CREATE TEMP TABLE IF NOT EXISTS member_seen (issue_id INTEGER, document_id INTEGER, PRIMARY KEY (issue_id, document_id))`); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM member_seen`); err != nil {
			return err
		}
		for _, m := range members {
			res, err := tx.ExecContext(ctx, `INSERT INTO issue_document (issue_id, document_id, status, evidence, search_id) VALUES (?, ?, 'suggested', ?, ?)
				ON CONFLICT (issue_id, document_id) DO UPDATE SET evidence = excluded.evidence, search_id = excluded.search_id WHERE status = 'suggested'`,
				m.IssueID, m.DocumentID, m.Evidence, m.SearchID)
			if err != nil {
				return err
			}
			if n, _ := res.RowsAffected(); n > 0 {
				added++
			}
			if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO member_seen VALUES (?, ?)`, m.IssueID, m.DocumentID); err != nil {
				return err
			}
		}
		res, err := tx.ExecContext(ctx, `DELETE FROM issue_document WHERE status = 'suggested'
			AND issue_id IN (SELECT id FROM issue WHERE status = 'approved')
			AND NOT EXISTS (SELECT 1 FROM member_seen m WHERE m.issue_id = issue_document.issue_id AND m.document_id = issue_document.document_id)`)
		if err != nil {
			return err
		}
		n, _ := res.RowsAffected()
		removed += int(n)
		return nil
	})
	return added, removed, err
}

func eachTx(ctx context.Context, tx *sql.Tx, q string, args []any, fn func(*sql.Rows) error) error {
	rows, err := tx.QueryContext(ctx, q, args...)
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

var slugJunk = regexp.MustCompile(`[^a-z0-9]+`)

// Slugify turns a title into a URL slug.
func Slugify(title string) string {
	s := strings.Trim(slugJunk.ReplaceAllString(strings.ToLower(title), "-"), "-")
	if len(s) > 60 {
		s = strings.TrimRight(s[:60], "-")
	}
	if s == "" {
		s = "issue"
	}
	return s
}

type queryer interface {
	QueryRowContext(ctx context.Context, q string, args ...any) *sql.Row
}

func uniqueSlug(ctx context.Context, q queryer, title string) (string, error) {
	base := Slugify(title)
	slug := base
	for n := 2; ; n++ {
		var x int
		err := q.QueryRowContext(ctx, `SELECT 1 FROM issue WHERE slug = ?`, slug).Scan(&x)
		if errors.Is(err, sql.ErrNoRows) {
			return slug, nil
		}
		if err != nil {
			return "", err
		}
		slug = fmt.Sprintf("%s-%d", base, n)
	}
}

// ErrBadIssue is returned for an unknown status or an empty title.
var ErrBadIssue = errors.New("bad issue status or title")

// IssueDecision changes an issue. Empty fields are left as they are.
type IssueDecision struct {
	Status  string // approved, rejected
	Title   string
	Summary *string
}

// DecideIssue approves, rejects, renames or re-summarizes an issue.
// Approving a suggested issue approves its suggested documents and sets
// the slug from the title; an approved issue's slug never changes.
func (s *Store) DecideIssue(ctx context.Context, id model.ID, d IssueDecision) error {
	switch d.Status {
	case "", IssueApproved, IssueRejected:
	default:
		return ErrBadIssue
	}
	return s.tx(ctx, func(tx *sql.Tx) error {
		var status string
		if err := tx.QueryRowContext(ctx, `SELECT status FROM issue WHERE id = ?`, id).Scan(&status); errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		if t := strings.TrimSpace(d.Title); t != "" {
			if _, err := tx.ExecContext(ctx, `UPDATE issue SET title = ? WHERE id = ?`, t, id); err != nil {
				return err
			}
		} else if d.Title != "" {
			return ErrBadIssue
		}
		if d.Summary != nil {
			if _, err := tx.ExecContext(ctx, `UPDATE issue SET summary = ? WHERE id = ?`, strings.TrimSpace(*d.Summary), id); err != nil {
				return err
			}
		}
		switch {
		case d.Status == IssueApproved && status != IssueApproved:
			// The slug follows the title it is approved with, and then stays.
			var title, slug string
			if err := tx.QueryRowContext(ctx, `SELECT title, slug FROM issue WHERE id = ?`, id).Scan(&title, &slug); err != nil {
				return err
			}
			if Slugify(title) != slug {
				newSlug, err := uniqueSlug(ctx, tx, title)
				if err != nil {
					return err
				}
				if _, err := tx.ExecContext(ctx, `UPDATE issue SET slug = ? WHERE id = ?`, newSlug, id); err != nil {
					return err
				}
			}
			if _, err := tx.ExecContext(ctx, `UPDATE issue SET status = 'approved', signature = '', decided_at = ? WHERE id = ?`, now(), id); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `UPDATE issue_document SET status = 'approved' WHERE issue_id = ? AND status = 'suggested'`, id); err != nil {
				return err
			}
		case d.Status == IssueRejected && status == IssueSuggested:
			// Keep the row (with its signature) so the group isn't suggested again.
			if _, err := tx.ExecContext(ctx, `UPDATE issue SET status = 'rejected', decided_at = ? WHERE id = ?`, now(), id); err != nil {
				return err
			}
		case d.Status == IssueRejected && status == IssueApproved:
			return fmt.Errorf("%w: an approved issue is deleted, not rejected", ErrBadIssue)
		}
		return nil
	})
}

// SetIssueMember approves, rejects or adds a document in an issue.
// "approved" adds the document if it isn't there; "rejected" removes it
// from the issue and keeps it from being suggested again.
func (s *Store) SetIssueMember(ctx context.Context, issueID, docID model.ID, status string) error {
	if status != IssueApproved && status != IssueRejected {
		return ErrBadIssue
	}
	var x int
	if err := s.db.QueryRowContext(ctx, `SELECT 1 FROM issue WHERE id = ?`, issueID).Scan(&x); errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	} else if err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO issue_document (issue_id, document_id, status) VALUES (?, ?, ?)
		ON CONFLICT (issue_id, document_id) DO UPDATE SET status = excluded.status`, issueID, docID, status)
	return err
}

// CreateIssue makes an approved issue by hand.
func (s *Store) CreateIssue(ctx context.Context, title string, docs []model.ID) (model.ID, error) {
	return s.CreateIssueFromSearch(ctx, title, docs, nil)
}

// CreateIssueFromSearch makes an approved issue holding docs that, when
// search is not nil, keeps watching it.
func (s *Store) CreateIssueFromSearch(ctx context.Context, title string, docs []model.ID, search *IssueSearch) (model.ID, error) {
	title = strings.TrimSpace(title)
	if title == "" {
		return 0, ErrBadIssue
	}
	var id model.ID
	err := s.tx(ctx, func(tx *sql.Tx) error {
		slug, err := uniqueSlug(ctx, tx, title)
		if err != nil {
			return err
		}
		ts := now()
		if err := tx.QueryRowContext(ctx, `INSERT INTO issue (slug, title, status, origin, created_at, decided_at) VALUES (?, ?, 'approved', 'manual', ?, ?) RETURNING id`,
			slug, title, ts, ts).Scan(&id); err != nil {
			return err
		}
		return addToIssue(ctx, tx, id, docs, search)
	})
	return id, err
}

// MergeIssues moves every document and search of issue from into issue
// into, then deletes from. Merging a suggested issue accepts its documents;
// additions only suggested for an approved one stay suggestions.
func (s *Store) MergeIssues(ctx context.Context, into, from model.ID) error {
	if into == from {
		return ErrBadIssue
	}
	return s.tx(ctx, func(tx *sql.Tx) error {
		var status string
		for _, id := range []model.ID{into, from} {
			if err := tx.QueryRowContext(ctx, `SELECT status FROM issue WHERE id = ?`, id).Scan(&status); errors.Is(err, sql.ErrNoRows) {
				return ErrNotFound
			} else if err != nil {
				return err
			}
		}
		// status is now from's.
		accept := status != IssueApproved
		if _, err := tx.ExecContext(ctx, `UPDATE OR IGNORE issue_search SET issue_id = ? WHERE issue_id = ?`, into, from); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO issue_document (issue_id, document_id, status, evidence, search_id)
			SELECT ?, document_id, CASE WHEN status = 'suggested' AND ? THEN 'approved' ELSE status END, evidence, search_id FROM issue_document WHERE issue_id = ?
			ON CONFLICT (issue_id, document_id) DO UPDATE SET status = 'approved' WHERE status = 'suggested' AND excluded.status = 'approved'`, into, accept, from); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `DELETE FROM issue WHERE id = ?`, from)
		return err
	})
}

// DeleteIssue removes an issue (its documents stay).
func (s *Store) DeleteIssue(ctx context.Context, id model.ID) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM issue WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// Issues lists issues with their members, newest activity first. status ""
// lists suggested and approved issues.
func (s *Store) Issues(ctx context.Context, status string) ([]IssueView, error) {
	where, args := "status IN ('suggested', 'approved')", []any{}
	if status != "" {
		where, args = "status = ?", []any{status}
	}
	var out []IssueView
	if err := s.each(ctx, `SELECT id, slug, title, summary, status, origin, evidence FROM issue WHERE `+where+` ORDER BY id`, args, func(r *sql.Rows) error {
		var v IssueView
		if err := r.Scan(&v.ID, &v.Slug, &v.Title, &v.Summary, &v.Status, &v.Origin, &v.Evidence); err != nil {
			return err
		}
		out = append(out, v)
		return nil
	}); err != nil {
		return nil, err
	}
	for i := range out {
		if err := s.loadMembers(ctx, &out[i]); err != nil {
			return nil, err
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[j].LastDate.Before(out[i].LastDate) })
	return out, nil
}

// IssueBySlug loads one issue by slug or numeric id.
func (s *Store) IssueBySlug(ctx context.Context, key string) (*IssueView, error) {
	var v IssueView
	err := s.db.QueryRowContext(ctx, `SELECT id, slug, title, summary, status, origin, evidence FROM issue WHERE slug = ? OR CAST(id AS TEXT) = ? ORDER BY slug = ? DESC LIMIT 1`,
		key, key, key).Scan(&v.ID, &v.Slug, &v.Title, &v.Summary, &v.Status, &v.Origin, &v.Evidence)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if err := s.loadMembers(ctx, &v); err != nil {
		return nil, err
	}
	return &v, nil
}

func (s *Store) loadMembers(ctx context.Context, v *IssueView) error {
	v.Members = nil
	err := s.each(ctx, `
SELECT d.id, d.external_id, d.title, d.doc_type, m.status, m.evidence,
       COALESCE((SELECT min(occurred_on) FROM document_event e WHERE e.document_id = d.id AND occurred_on <> ''), ''),
       COALESCE((SELECT max(occurred_on) FROM document_event e WHERE e.document_id = d.id AND occurred_on <> ''), '')
FROM issue_document m JOIN document d ON d.id = m.document_id
WHERE m.issue_id = ? AND m.status <> 'rejected'
ORDER BY 7, d.external_id`, []any{v.ID}, func(r *sql.Rows) error {
		var m IssueMember
		var first, last string
		if err := r.Scan(&m.DocumentID, &m.Number, &m.Title, &m.DocType, &m.Status, &m.Evidence, &first, &last); err != nil {
			return err
		}
		m.FirstDate, m.LastDate = dateOf(first), dateOf(last)
		if !m.FirstDate.IsZero() && (v.FirstDate.IsZero() || m.FirstDate.Before(v.FirstDate)) {
			v.FirstDate = m.FirstDate
		}
		if v.LastDate.Before(m.LastDate) {
			v.LastDate = m.LastDate
		}
		v.Members = append(v.Members, m)
		return nil
	})
	return err
}

// TimelineEntry is one history event of a document in an issue.
type TimelineEntry struct {
	Date      model.Date
	Number    string
	Title     string
	Body      string
	Action    string
	ActionRaw string
	// MeetingDate and BodySlug identify the meeting, when the event has one.
	MeetingDate model.Date
	BodySlug    string
}

// IssueTimeline lists the history events of an issue's approved and
// suggested documents, oldest first.
func (s *Store) IssueTimeline(ctx context.Context, issueID model.ID) ([]TimelineEntry, error) {
	var out []TimelineEntry
	err := s.each(ctx, `
SELECT e.occurred_on, d.external_id, d.title, COALESCE(b.name, ''), e.action, e.action_raw,
       COALESCE(m.date, ''), COALESCE(b.slug, '')
FROM issue_document im
JOIN document d ON d.id = im.document_id
JOIN document_event e ON e.document_id = d.id
LEFT JOIN body b ON b.id = e.body_id
LEFT JOIN meeting m ON m.id = e.meeting_id
WHERE im.issue_id = ? AND im.status <> 'rejected'
ORDER BY e.occurred_on, d.external_id, e.seq`, []any{issueID}, func(r *sql.Rows) error {
		var t TimelineEntry
		var on, mDate, bSlug string
		if err := r.Scan(&on, &t.Number, &t.Title, &t.Body, &t.Action, &t.ActionRaw, &mDate, &bSlug); err != nil {
			return err
		}
		t.Date = dateOf(on)
		if mDate != "" {
			t.MeetingDate, t.BodySlug = dateOf(mDate), bSlug
		}
		out = append(out, t)
		return nil
	})
	return out, err
}
