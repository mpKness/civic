package store

import (
	"context"
	"database/sql"
	"strings"

	"github.com/mpKness/civic/internal/model"
)

// Slug turns a display name into a URL path segment: "Tiffany Koyama Lane"
// becomes "tiffany-koyama-lane", and "Juan Carlos González" becomes
// "juan-carlos-gonzalez" (accents dropped, not the letters).
func Slug(s string) string {
	var b strings.Builder
	dash := false
	for _, r := range foldAccents.Replace(strings.ToLower(s)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			dash = false
		} else if !dash && b.Len() > 0 {
			b.WriteByte('-')
			dash = true
		}
	}
	return strings.TrimSuffix(b.String(), "-")
}

var foldAccents = strings.NewReplacer(
	"á", "a", "à", "a", "â", "a", "ä", "a", "ã", "a", "å", "a",
	"é", "e", "è", "e", "ê", "e", "ë", "e",
	"í", "i", "ì", "i", "î", "i", "ï", "i",
	"ó", "o", "ò", "o", "ô", "o", "ö", "o", "õ", "o", "ø", "o",
	"ú", "u", "ù", "u", "û", "u", "ü", "u",
	"ñ", "n", "ç", "c", "ý", "y", "ÿ", "y", "æ", "ae", "œ", "oe", "ß", "ss",
)

// MembershipInfo is a membership with its body's name.
type MembershipInfo struct {
	model.Membership
	BodyName string
	BodySlug string
}

// Member is a person who sits or sat on a body.
type Member struct {
	Person      model.Person
	Slug        string
	Memberships []MembershipInfo
	Votes       int // roll call votes recorded for this person
}

// Members returns everyone with a membership, sorted by sort name.
func (s *Store) Members(ctx context.Context) ([]Member, error) {
	var out []Member
	idx := map[model.ID]int{}
	err := s.each(ctx, `
		SELECT p.id, p.display_name, p.sort_name, m.body_id, b.name, b.slug, m.role, m.district, m.start, m."end",
			(SELECT count(*) FROM vote v WHERE v.person_id = p.id)
		FROM person p
		JOIN membership m ON m.person_id = p.id
		JOIN body b ON b.id = m.body_id
		ORDER BY CASE WHEN p.sort_name = '' THEN p.display_name ELSE p.sort_name END, m.start`, nil, func(r *sql.Rows) error {
		var p model.Person
		var mi MembershipInfo
		var start, end string
		var votes int
		if err := r.Scan(&p.ID, &p.DisplayName, &p.SortName, &mi.BodyID, &mi.BodyName, &mi.BodySlug, &mi.Role, &mi.District, &start, &end, &votes); err != nil {
			return err
		}
		mi.PersonID, mi.Start, mi.End = p.ID, dateOf(start), dateOf(end)
		i, ok := idx[p.ID]
		if !ok {
			i = len(out)
			idx[p.ID] = i
			out = append(out, Member{Person: p, Slug: Slug(p.DisplayName), Votes: votes})
		}
		out[i].Memberships = append(out[i].Memberships, mi)
		return nil
	})
	return out, err
}

// VoteFilter narrows a person's voting record. Zero values mean "any".
type VoteFilter struct {
	Since, Until   model.Date // meeting date
	Query          string     // document number, identifier or title
	JurisdictionID model.ID   // documents of one government
}

func (f VoteFilter) where(dateCol string) (string, []any) {
	var where []string
	var args []any
	if !f.Since.IsZero() {
		where = append(where, dateCol+` >= ?`)
		args = append(args, f.Since.String())
	}
	if !f.Until.IsZero() {
		where = append(where, dateCol+` <= ?`)
		args = append(args, f.Until.String())
	}
	if q := strings.TrimSpace(f.Query); q != "" {
		like := "%" + escapeLike(q) + "%"
		where = append(where, `(d.external_id = ? OR d.title LIKE ? ESCAPE '\' OR d.short_title LIKE ? ESCAPE '\'
			OR d.id IN (SELECT document_id FROM document_identifier WHERE value = ?))`)
		args = append(args, q, like, like, q)
	}
	if f.JurisdictionID != 0 {
		where = append(where, `d.jurisdiction_id = ?`)
		args = append(args, f.JurisdictionID)
	}
	if len(where) == 0 {
		return "", nil
	}
	return " AND " + strings.Join(where, " AND "), args
}

// PersonVote is one roll call a person voted in.
type PersonVote struct {
	RollCallID     model.ID
	Date           model.Date
	BodyName       string
	BodySlug       string
	DocumentNumber string
	DocumentTitle  string
	ShortTitle     string
	Question       string // the roll call's question, else the motion's text
	Result         model.MotionResult
	Value          model.VoteValue
	ValueRaw       string
	Yes, No        int // the roll call's yes and no votes
	DocType        string
	Department     string
	Amendment      string // the motion's amendment label, if any
}

// PersonVotes returns every roll call vote recorded for a person, newest first.
func (s *Store) PersonVotes(ctx context.Context, personID model.ID, f VoteFilter) ([]PersonVote, error) {
	cond, args := f.where("e.occurred_on")
	q := `
		SELECT rc.id, e.occurred_on, COALESCE(b.name, ''), COALESCE(b.slug, ''), d.external_id, d.title, d.short_title,
			CASE WHEN rc.question_raw <> '' THEN rc.question_raw ELSE COALESCE(mo.text_raw, '') END,
			rc.result, v.value, v.value_raw,
			(SELECT count(*) FROM vote x WHERE x.roll_call_id = rc.id AND x.value = 'yes'),
			(SELECT count(*) FROM vote x WHERE x.roll_call_id = rc.id AND x.value = 'no'),
			d.doc_type, d.department, COALESCE(mo.amendment_label, '')
		FROM vote v
		JOIN roll_call rc ON rc.id = v.roll_call_id
		JOIN document_event e ON e.id = rc.event_id
		JOIN document d ON d.id = e.document_id
		LEFT JOIN body b ON b.id = e.body_id
		LEFT JOIN motion mo ON mo.id = rc.motion_id
		WHERE v.person_id = ?` + cond + `
		ORDER BY e.occurred_on DESC, d.external_id DESC, e.seq DESC, rc.seq DESC, rc.id DESC`
	var out []PersonVote
	err := s.each(ctx, q, append([]any{personID}, args...), func(r *sql.Rows) error {
		var pv PersonVote
		var on, result, value string
		if err := r.Scan(&pv.RollCallID, &on, &pv.BodyName, &pv.BodySlug, &pv.DocumentNumber, &pv.DocumentTitle, &pv.ShortTitle,
			&pv.Question, &result, &value, &pv.ValueRaw, &pv.Yes, &pv.No, &pv.DocType, &pv.Department, &pv.Amendment); err != nil {
			return err
		}
		pv.Date, pv.Result, pv.Value = dateOf(on), model.MotionResult(result), model.VoteValue(value)
		out = append(out, pv)
		return nil
	})
	return out, err
}

// PersonMotionCounts counts the motions a person moved and seconded.
func (s *Store) PersonMotionCounts(ctx context.Context, personID model.ID, f VoteFilter) (moved, seconded int, err error) {
	cond, args := f.where("e.occurred_on")
	q := `
		SELECT COALESCE(SUM(mo.mover_person_id = ?), 0), COALESCE(SUM(mo.seconder_person_id = ?), 0)
		FROM motion mo
		JOIN document_event e ON e.id = mo.event_id
		JOIN document d ON d.id = e.document_id
		WHERE (mo.mover_person_id = ? OR mo.seconder_person_id = ?)` + cond
	err = s.db.QueryRowContext(ctx, q, append([]any{personID, personID, personID, personID}, args...)...).Scan(&moved, &seconded)
	return moved, seconded, err
}

// Bodies maps body IDs to bodies.
func (s *Store) Bodies(ctx context.Context) (map[model.ID]model.Body, error) {
	out := map[model.ID]model.Body{}
	err := s.each(ctx, `SELECT id, jurisdiction_id, parent_id, slug, name, kind FROM body`, nil, func(r *sql.Rows) error {
		var b model.Body
		var parent sql.NullInt64
		if err := r.Scan(&b.ID, &b.JurisdictionID, &parent, &b.Slug, &b.Name, &b.Kind); err != nil {
			return err
		}
		b.ParentID = idOf(parent)
		out[b.ID] = b
		return nil
	})
	return out, err
}
