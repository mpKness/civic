package store

import (
	"context"
	"database/sql"
	"strings"

	"github.com/mpKness/civic/internal/model"
)

// RollCallVote is one person's vote in one roll call.
type RollCallVote struct {
	RollCallID model.ID
	PersonID   model.ID // 0 when the name on the page wasn't matched to anyone
	Value      model.VoteValue
	Date       model.Date // the meeting date
}

// RollCallVotes returns every vote in roll calls whose meeting date (and
// document) match f, grouped by roll call.
func (s *Store) RollCallVotes(ctx context.Context, f VoteFilter) ([]RollCallVote, error) {
	cond, args := f.where("e.occurred_on")
	q := `
		SELECT v.roll_call_id, COALESCE(v.person_id, 0), v.value, e.occurred_on
		FROM vote v
		JOIN roll_call rc ON rc.id = v.roll_call_id
		JOIN document_event e ON e.id = rc.event_id
		JOIN document d ON d.id = e.document_id
		WHERE 1 = 1` + cond + `
		ORDER BY v.roll_call_id, v.person_id`
	var out []RollCallVote
	err := s.each(ctx, q, args, func(r *sql.Rows) error {
		var v RollCallVote
		var value, on string
		if err := r.Scan(&v.RollCallID, &v.PersonID, &value, &on); err != nil {
			return err
		}
		v.Value, v.Date = model.VoteValue(value), dateOf(on)
		out = append(out, v)
		return nil
	})
	return out, err
}

// IntroducedDocument is a document with an "Introduced by" line.
type IntroducedDocument struct {
	Number         string
	DocType        string
	Title          string
	ShortTitle     string
	Status         model.DocumentStatus
	StatusRaw      string
	AmendedByBody  bool
	IntroducedBy   string
	IntroducedByID model.ID   // set by the parser only when the line names one known person
	FirstHeard     model.Date // the date of the document's first recorded event
	FinalAction    model.Date
	Department     string
}

// IntroducedDocuments returns documents that say who introduced them, whose
// first recorded event falls in f's dates, newest first.
func (s *Store) IntroducedDocuments(ctx context.Context, f VoteFilter) ([]IntroducedDocument, error) {
	cond, args := f.where("first_heard")
	q := `
		SELECT * FROM (
			SELECT d.id, d.jurisdiction_id, d.external_id, d.doc_type, d.title, d.short_title, d.status, d.status_raw, d.amended_by_body,
				d.introduced_by_text, COALESCE(d.introduced_by_person_id, 0),
				COALESCE((SELECT min(e.occurred_on) FROM document_event e WHERE e.document_id = d.id AND e.occurred_on <> ''), '') AS first_heard,
				d.final_action_date, d.department
			FROM document d
			WHERE d.introduced_by_text <> ''
		) d WHERE 1 = 1` + cond + `
		ORDER BY first_heard DESC, external_id DESC`
	var out []IntroducedDocument
	err := s.each(ctx, q, args, func(r *sql.Rows) error {
		var d IntroducedDocument
		var status, first, final string
		var amended int
		var id, jur model.ID
		if err := r.Scan(&id, &jur, &d.Number, &d.DocType, &d.Title, &d.ShortTitle, &status, &d.StatusRaw, &amended,
			&d.IntroducedBy, &d.IntroducedByID, &first, &final, &d.Department); err != nil {
			return err
		}
		d.Status, d.AmendedByBody = model.DocumentStatus(status), amended == 1
		d.FirstHeard, d.FinalAction = dateOf(first), dateOf(final)
		out = append(out, d)
		return nil
	})
	return out, err
}

// sponsorTitles are the offices that come before a name in "Introduced by".
var sponsorTitles = []string{"council vice president", "council president", "councilor", "commissioner", "mayor", "auditor"}

// Sponsor is one name in an "Introduced by" line.
type Sponsor struct {
	Name     string   // as written, with its title
	PersonID model.ID // 0 when the name matches no member, or more than one
}

// Sponsors splits an "Introduced by" line ("Councilor Pat Green; Council
// President Lee Gray") and matches each name to a member by full display
// name, keeping the order given. Surnames alone are never matched: two
// councilors can share one.
func Sponsors(introducedBy string, members []Member) []Sponsor {
	var out []Sponsor
	for _, item := range strings.Split(introducedBy, ";") {
		item = strings.Join(strings.Fields(item), " ")
		if item == "" {
			continue
		}
		name := strings.ToLower(item)
		for _, t := range sponsorTitles {
			if rest, ok := strings.CutPrefix(name, t+" "); ok {
				name = rest
				break
			}
		}
		sp := Sponsor{Name: item}
		matches := map[model.ID]bool{} // a person may be listed once per membership
		for _, m := range members {
			if strings.EqualFold(name, strings.Join(strings.Fields(m.Person.DisplayName), " ")) {
				sp.PersonID = m.Person.ID
				matches[m.Person.ID] = true
			}
		}
		if len(matches) != 1 {
			sp.PersonID = 0
		}
		out = append(out, sp)
	}
	return out
}
