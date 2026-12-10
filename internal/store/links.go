package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/mpKness/civic/internal/model"
)

// Link kinds a person can choose. Suggestions start as cites (from a
// reference) or related (from similarity).
var LinkKinds = []string{"cites", "amends", "replaces", "repeals", "related", "companion"}

// Symmetric reports whether a link kind has no direction.
func Symmetric(kind string) bool { return kind == "related" || kind == "companion" }

// Link statuses.
const (
	LinkSuggested = "suggested"
	LinkApproved  = "approved"
	LinkRejected  = "rejected"
)

// Link is a typed link from one document to another. The target is a
// stored document (To) or, when only listed, a number (ToValue).
type Link struct {
	ID        model.ID
	From      model.ID
	To        model.ID
	ToValue   string
	Kind      string
	Status    string
	Origin    string // reference, similar, manual
	Evidence  string
	Score     float64
	CreatedAt time.Time
	DecidedAt time.Time
	DecidedBy string
}

func targetKey(to model.ID, value string) string {
	if to != 0 {
		return "doc:" + strconv.FormatInt(to, 10)
	}
	return "num:" + value
}

// SyncSuggestions records a full set of suggestions from one run. New pairs
// are added as suggested; pairs still suggested get fresh evidence and kind;
// approved and rejected pairs are left alone. Suggestions from an earlier
// run that this run no longer makes are removed. A suggestion whose listed
// target has since been stored is moved onto the stored document.
func (s *Store) SyncSuggestions(ctx context.Context, links []Link) (added, removed int, err error) {
	err = s.tx(ctx, func(tx *sql.Tx) error {
		// Retarget rows that point at a number whose document is now stored.
		if _, err := tx.ExecContext(ctx, `
UPDATE OR IGNORE document_link SET
    to_document_id = (SELECT i.document_id FROM document_identifier i WHERE i.value = document_link.to_value ORDER BY i.document_id LIMIT 1),
    target_key = 'doc:' || (SELECT i.document_id FROM document_identifier i WHERE i.value = document_link.to_value ORDER BY i.document_id LIMIT 1),
    to_value = ''
WHERE to_document_id IS NULL AND to_value <> ''
  AND EXISTS (SELECT 1 FROM document_identifier i WHERE i.value = document_link.to_value)`); err != nil {
			return fmt.Errorf("retarget links: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `CREATE TEMP TABLE IF NOT EXISTS link_seen (id INTEGER PRIMARY KEY)`); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM link_seen`); err != nil {
			return err
		}
		ts := now()
		for _, l := range links {
			from, to := l.From, l.To
			if Symmetric(l.Kind) && to != 0 && to < from {
				from, to = to, from
			}
			if from == to {
				continue
			}
			key := targetKey(to, l.ToValue)
			var id model.ID
			err := tx.QueryRowContext(ctx, `SELECT id FROM document_link WHERE from_document_id = ? AND target_key = ?`, from, key).Scan(&id)
			inserted := errors.Is(err, sql.ErrNoRows)
			if err != nil && !inserted {
				return err
			}
			err = tx.QueryRowContext(ctx, `
INSERT INTO document_link (from_document_id, to_document_id, to_value, target_key, kind, status, origin, evidence, score, created_at)
VALUES (?, ?, ?, ?, ?, 'suggested', ?, ?, ?, ?)
ON CONFLICT (from_document_id, target_key) DO UPDATE SET
    kind = CASE WHEN status = 'suggested' THEN excluded.kind ELSE kind END,
    evidence = CASE WHEN status = 'suggested' THEN excluded.evidence ELSE evidence END,
    score = excluded.score
RETURNING id`, from, nullID(to), valueIf(to, l.ToValue), key, l.Kind, l.Origin, l.Evidence, l.Score, ts).Scan(&id)
			if err != nil {
				return fmt.Errorf("suggest link: %w", err)
			}
			if inserted {
				added++
			}
			if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO link_seen(id) VALUES (?)`, id); err != nil {
				return err
			}
		}
		res, err := tx.ExecContext(ctx, `DELETE FROM document_link WHERE status = 'suggested' AND origin <> 'manual' AND id NOT IN (SELECT id FROM link_seen)`)
		if err != nil {
			return err
		}
		n, _ := res.RowsAffected()
		removed = int(n)
		return nil
	})
	return added, removed, err
}

func valueIf(to model.ID, v string) string {
	if to != 0 {
		return ""
	}
	return v
}

// ErrBadLink is returned for an unknown link kind or status.
var ErrBadLink = errors.New("unknown link kind or status")

// DecideLink sets a link's status and, if kind is not empty, its kind.
func (s *Store) DecideLink(ctx context.Context, id model.ID, status, kind, by string) error {
	switch status {
	case LinkApproved, LinkRejected, LinkSuggested:
	default:
		return ErrBadLink
	}
	if kind != "" && !validKind(kind) {
		return ErrBadLink
	}
	decided := now()
	if status == LinkSuggested {
		decided, by = "", ""
	}
	res, err := s.db.ExecContext(ctx, `UPDATE document_link SET status = ?, kind = COALESCE(NULLIF(?, ''), kind), decided_at = ?, decided_by = ? WHERE id = ?`,
		status, kind, decided, by, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func validKind(k string) bool {
	for _, x := range LinkKinds {
		if x == k {
			return true
		}
	}
	return false
}

// AddLink records a link a person made by hand, approved.
func (s *Store) AddLink(ctx context.Context, from, to model.ID, kind, evidence, by string) (model.ID, error) {
	if !validKind(kind) {
		return 0, ErrBadLink
	}
	if Symmetric(kind) && to < from {
		from, to = to, from
	}
	ts := now()
	var id model.ID
	err := s.db.QueryRowContext(ctx, `
INSERT INTO document_link (from_document_id, to_document_id, target_key, kind, status, origin, evidence, created_at, decided_at, decided_by)
VALUES (?, ?, ?, ?, 'approved', 'manual', ?, ?, ?, ?)
ON CONFLICT (from_document_id, target_key) DO UPDATE SET kind = excluded.kind, status = 'approved', decided_at = excluded.decided_at, decided_by = excluded.decided_by
RETURNING id`, from, to, targetKey(to, ""), kind, evidence, ts, ts, by).Scan(&id)
	return id, err
}

// LinkView is a link with both ends described for display.
type LinkView struct {
	Link
	FromNumber string
	FromTitle  string
	FromType   string
	ToNumber   string // stored target's document number, or the listed number
	ToTitle    string
	ToType     string
	ToURL      string // listed target's URL when not stored
	Stored     bool   // the target is a stored document
}

// LinkFilter selects links.
type LinkFilter struct {
	ID       model.ID // one link; 0 for all
	Status   string   // "" for all
	Document model.ID // links from or to this document; 0 for all
	Limit    int
	Offset   int
}

// Links lists links, best suggestions first.
func (s *Store) Links(ctx context.Context, f LinkFilter) ([]LinkView, error) {
	where, args := "1 = 1", []any{}
	if f.ID != 0 {
		where += " AND l.id = ?"
		args = append(args, f.ID)
	}
	if f.Status != "" {
		where += " AND l.status = ?"
		args = append(args, f.Status)
	}
	if f.Document != 0 {
		where += " AND (l.from_document_id = ? OR l.to_document_id = ?)"
		args = append(args, f.Document, f.Document)
	}
	limit := f.Limit
	if limit <= 0 {
		limit = -1
	}
	args = append(args, limit, f.Offset)
	var out []LinkView
	err := s.each(ctx, `
SELECT l.id, l.from_document_id, COALESCE(l.to_document_id, 0), l.to_value, l.kind, l.status, l.origin, l.evidence, l.score,
       l.created_at, l.decided_at, l.decided_by,
       fd.external_id, fd.title, fd.doc_type,
       COALESCE(td.external_id, ''), COALESCE(td.title, ''), COALESCE(td.doc_type, ''),
       COALESCE(c.external_id, ''), COALESCE(c.number, ''), COALESCE(c.title, ''), COALESCE(c.doc_type, ''), COALESCE(c.url, '')
FROM document_link l
JOIN document fd ON fd.id = l.from_document_id
LEFT JOIN document td ON td.id = l.to_document_id
LEFT JOIN document_catalog c ON l.to_document_id IS NULL AND c.id = (
    SELECT c2.id FROM document_catalog c2 WHERE c2.external_id = l.to_value OR c2.number = l.to_value ORDER BY c2.id LIMIT 1)
WHERE `+where+`
ORDER BY CASE l.status WHEN 'suggested' THEN 0 WHEN 'approved' THEN 1 ELSE 2 END, l.score DESC, l.id
LIMIT ? OFFSET ?`, args, func(r *sql.Rows) error {
		var v LinkView
		var created, decided, cExt, cNum, cTitle, cType, cURL string
		if err := r.Scan(&v.ID, &v.From, &v.To, &v.ToValue, &v.Kind, &v.Status, &v.Origin, &v.Evidence, &v.Score,
			&created, &decided, &v.DecidedBy, &v.FromNumber, &v.FromTitle, &v.FromType,
			&v.ToNumber, &v.ToTitle, &v.ToType, &cExt, &cNum, &cTitle, &cType, &cURL); err != nil {
			return err
		}
		v.CreatedAt, v.DecidedAt, v.Stored = timeOf(created), timeOf(decided), v.To != 0
		if !v.Stored {
			v.ToNumber, v.ToTitle, v.ToType, v.ToURL = firstNonEmptyStr(cExt, v.ToValue), cTitle, cType, cURL
			if cExt == "" && cNum != "" {
				v.ToNumber = cNum
			}
		}
		out = append(out, v)
		return nil
	})
	return out, err
}

// LinkCounts counts links by status.
func (s *Store) LinkCounts(ctx context.Context) (map[string]int, error) {
	out := map[string]int{}
	err := s.each(ctx, `SELECT status, count(*) FROM document_link GROUP BY status`, nil, func(r *sql.Rows) error {
		var st string
		var n int
		if err := r.Scan(&st, &n); err != nil {
			return err
		}
		out[st] = n
		return nil
	})
	return out, err
}

func firstNonEmptyStr(ss ...string) string {
	for _, s := range ss {
		if s != "" {
			return s
		}
	}
	return ""
}
