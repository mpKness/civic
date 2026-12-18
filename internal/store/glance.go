package store

import (
	"context"
	"database/sql"
	"strings"

	"github.com/mpKness/civic/internal/model"
)

// The "glance" queries feed the at-a-glance parts of the UI: outcome pills,
// vote bars, progress tracks, weekly summaries. They report what the records
// say: outcomes come from the source's actions and stated results, and
// tallies are counts of recorded votes, never used to infer an outcome.

// Tally counts the votes in one roll call.
type Tally struct {
	RollCallID model.ID
	Yes        int
	No         int
	Absent     int // absent or excused
	Other      int // abstained, recused, ...
	Result     model.MotionResult
}

// Glance is what a document list row needs beyond the document itself.
type Glance struct {
	Department string
	Summary    string
	// Tally is the document's latest main roll call: the latest one not on
	// an amendment, else the latest of any. Nil when none was recorded.
	Tally     *Tally
	TallyDate model.Date
	// FirstHeard is the date of the earliest history entry on or before
	// today; NextDate the earliest after today, from the history or an
	// upcoming agenda.
	FirstHeard model.Date
	NextDate   model.Date
	// SecondReading is set once the document was passed to second reading.
	SecondReading bool
	// Districts are council districts the document is linked to (approved).
	Districts []string
}

func inList(n int) string {
	return "(" + strings.TrimSuffix(strings.Repeat("?,", n), ",") + ")"
}

func idArgs(ids []model.ID) []any {
	out := make([]any, len(ids))
	for i, id := range ids {
		out[i] = id
	}
	return out
}

// DocumentGlances returns a Glance for each of ids. today decides which
// history entries are upcoming.
func (s *Store) DocumentGlances(ctx context.Context, ids []model.ID, today model.Date) (map[model.ID]*Glance, error) {
	out := map[model.ID]*Glance{}
	if len(ids) == 0 {
		return out, nil
	}
	in, args := inList(len(ids)), idArgs(ids)
	numbers := map[string]model.ID{}
	err := s.each(ctx, `SELECT id, department, summary, external_id FROM document WHERE id IN `+in, args, func(r *sql.Rows) error {
		g := &Glance{}
		var id model.ID
		var num string
		if err := r.Scan(&id, &g.Department, &g.Summary, &num); err != nil {
			return err
		}
		out[id] = g
		numbers[num] = id
		return nil
	})
	if err != nil {
		return nil, err
	}

	t := today.String()
	err = s.each(ctx, `SELECT document_id, occurred_on, action FROM document_event
		WHERE occurred_on <> '' AND document_id IN `+in+` ORDER BY document_id, occurred_on, seq`, args, func(r *sql.Rows) error {
		var id model.ID
		var on, action string
		if err := r.Scan(&id, &on, &action); err != nil {
			return err
		}
		g := out[id]
		if g == nil {
			return nil
		}
		d := dateOf(on)
		if on <= t {
			if g.FirstHeard.IsZero() {
				g.FirstHeard = d
			}
		} else if g.NextDate.IsZero() || on < g.NextDate.String() {
			g.NextDate = d
		}
		if model.EventAction(action) == model.ActionPassedToSecondReading && on <= t {
			g.SecondReading = true
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	// Upcoming agendas name documents by number.
	if len(numbers) > 0 {
		nums := make([]any, 0, len(numbers))
		for n := range numbers {
			nums = append(nums, n)
		}
		err = s.each(ctx, `SELECT a.document_number, MIN(m.date) FROM agenda_item a JOIN meeting m ON m.id = a.meeting_id
			WHERE m.date > ? AND a.document_number IN `+inList(len(nums))+` GROUP BY a.document_number`,
			append([]any{t}, nums...), func(r *sql.Rows) error {
				var num, on string
				if err := r.Scan(&num, &on); err != nil {
					return err
				}
				if g := out[numbers[num]]; g != nil && (g.NextDate.IsZero() || on < g.NextDate.String()) {
					g.NextDate = dateOf(on)
				}
				return nil
			})
		if err != nil {
			return nil, err
		}
	}

	tallies, err := s.mainTallies(ctx, `e.document_id IN `+in, args)
	if err != nil {
		return nil, err
	}
	for id, mt := range tallies {
		if g := out[id]; g != nil {
			g.Tally, g.TallyDate = &mt.Tally, mt.Date
		}
	}

	err = s.each(ctx, `SELECT document_id, name FROM document_area
		WHERE status = 'approved' AND layer = 'council_district' AND document_id IN `+in+` ORDER BY name`, args, func(r *sql.Rows) error {
		var id model.ID
		var name string
		if err := r.Scan(&id, &name); err != nil {
			return err
		}
		if g := out[id]; g != nil {
			g.Districts = append(g.Districts, name)
		}
		return nil
	})
	return out, err
}

type datedTally struct {
	Tally
	Date    model.Date
	EventID model.ID
}

// mainTallies returns, per document matched by cond (over document_event e),
// its latest main roll call: the latest not on an amendment motion, else the
// latest of any.
func (s *Store) mainTallies(ctx context.Context, cond string, args []any) (map[model.ID]datedTally, error) {
	type row struct {
		datedTally
		amendment bool
	}
	best := map[model.ID]row{}
	err := s.each(ctx, `
		SELECT e.document_id, e.id, e.occurred_on, rc.id, rc.result,
			(mo.id IS NOT NULL AND (mo.amendment_label <> '' OR mo.kind IN ('amend', 'substitute'))),
			COALESCE(SUM(v.value = 'yes'), 0), COALESCE(SUM(v.value = 'no'), 0),
			COALESCE(SUM(v.value IN ('absent', 'excused')), 0), COALESCE(SUM(v.value NOT IN ('yes', 'no', 'absent', 'excused')), 0)
		FROM roll_call rc
		JOIN document_event e ON e.id = rc.event_id
		LEFT JOIN motion mo ON mo.id = rc.motion_id
		LEFT JOIN vote v ON v.roll_call_id = rc.id
		WHERE `+cond+`
		GROUP BY rc.id
		ORDER BY e.document_id, e.occurred_on, e.seq, rc.seq, rc.id`, args, func(r *sql.Rows) error {
		var id model.ID
		var x row
		var on, result string
		if err := r.Scan(&id, &x.EventID, &on, &x.RollCallID, &result, &x.amendment, &x.Yes, &x.No, &x.Absent, &x.Other); err != nil {
			return err
		}
		x.Date, x.Result = dateOf(on), model.MotionResult(result)
		// Rows come oldest first: a later row replaces an earlier one,
		// except that an amendment vote never replaces a main vote.
		if prev, ok := best[id]; ok && x.amendment && !prev.amendment {
			return nil
		}
		best[id] = x
		return nil
	})
	if err != nil {
		return nil, err
	}
	out := make(map[model.ID]datedTally, len(best))
	for id, x := range best {
		out[id] = x.datedTally
	}
	return out, nil
}

// Activity is one document's appearance at a meeting.
type Activity struct {
	EventID        model.ID
	DocumentID     model.ID
	JurisdictionID model.ID
	Number         string
	DocType        string
	Title          string
	ShortTitle     string
	Department     string
	Summary        string
	Status         model.DocumentStatus
	StatusRaw      string
	Date           model.Date
	BodyName       string
	BodySlug       string
	Action         model.EventAction
	ActionRaw      string
	// Tally is the event's main roll call (see mainTallies), if any.
	Tally *Tally
	// First is set when this is the document's earliest history entry.
	First bool
}

// ActivityBetween returns every document history entry dated in [since,
// until], oldest first. jurisdictionID 0 means every government; bodySlug ""
// every body.
func (s *Store) ActivityBetween(ctx context.Context, since, until model.Date, jurisdictionID model.ID, bodySlug string) ([]Activity, error) {
	args := []any{since.String(), until.String(), jurisdictionID, jurisdictionID, bodySlug, bodySlug}
	var out []Activity
	err := s.each(ctx, `
		SELECT e.id, d.id, d.jurisdiction_id, d.external_id, d.doc_type, d.title, d.short_title, d.department, d.summary,
			d.status, d.status_raw, e.occurred_on, COALESCE(b.name, ''), COALESCE(b.slug, ''), e.action, e.action_raw,
			NOT EXISTS (SELECT 1 FROM document_event x WHERE x.document_id = d.id AND x.occurred_on <> ''
				AND (x.occurred_on < e.occurred_on OR (x.occurred_on = e.occurred_on AND x.seq < e.seq)))
		FROM document_event e
		JOIN document d ON d.id = e.document_id
		LEFT JOIN body b ON b.id = e.body_id
		WHERE e.occurred_on >= ? AND e.occurred_on <= ?
			AND (? = 0 OR d.jurisdiction_id = ?) AND (? = '' OR b.slug = ?)
		ORDER BY e.occurred_on, b.parent_id IS NOT NULL, b.name, d.external_id, e.seq`, args, func(r *sql.Rows) error {
		var a Activity
		var status, on, action string
		if err := r.Scan(&a.EventID, &a.DocumentID, &a.JurisdictionID, &a.Number, &a.DocType, &a.Title, &a.ShortTitle,
			&a.Department, &a.Summary, &status, &a.StatusRaw, &on, &a.BodyName, &a.BodySlug, &action, &a.ActionRaw, &a.First); err != nil {
			return err
		}
		a.Status, a.Date, a.Action = model.DocumentStatus(status), dateOf(on), model.EventAction(action)
		out = append(out, a)
		return nil
	})
	if err != nil || len(out) == 0 {
		return out, err
	}
	// Main tallies per event: run mainTallies keyed by event instead of
	// document by grouping on the event.
	byEvent := map[model.ID]*Activity{}
	ids := make([]model.ID, 0, len(out))
	for i := range out {
		byEvent[out[i].EventID] = &out[i]
		ids = append(ids, out[i].EventID)
	}
	tallies, err := s.eventTallies(ctx, ids)
	if err != nil {
		return nil, err
	}
	for id, t := range tallies {
		t := t
		byEvent[id].Tally = &t
	}
	return out, nil
}

// eventTallies is mainTallies per event.
func (s *Store) eventTallies(ctx context.Context, eventIDs []model.ID) (map[model.ID]Tally, error) {
	out := map[model.ID]Tally{}
	amend := map[model.ID]bool{}
	for start := 0; start < len(eventIDs); start += 500 {
		end := min(start+500, len(eventIDs))
		chunk := eventIDs[start:end]
		err := s.each(ctx, `
			SELECT rc.event_id, rc.id, rc.result,
				(mo.id IS NOT NULL AND (mo.amendment_label <> '' OR mo.kind IN ('amend', 'substitute'))),
				COALESCE(SUM(v.value = 'yes'), 0), COALESCE(SUM(v.value = 'no'), 0),
				COALESCE(SUM(v.value IN ('absent', 'excused')), 0), COALESCE(SUM(v.value NOT IN ('yes', 'no', 'absent', 'excused')), 0)
			FROM roll_call rc
			LEFT JOIN motion mo ON mo.id = rc.motion_id
			LEFT JOIN vote v ON v.roll_call_id = rc.id
			WHERE rc.event_id IN `+inList(len(chunk))+`
			GROUP BY rc.id
			ORDER BY rc.event_id, rc.seq, rc.id`, idArgs(chunk), func(r *sql.Rows) error {
			var ev model.ID
			var t Tally
			var result string
			var isAmend bool
			if err := r.Scan(&ev, &t.RollCallID, &result, &isAmend, &t.Yes, &t.No, &t.Absent, &t.Other); err != nil {
				return err
			}
			t.Result = model.MotionResult(result)
			if _, ok := out[ev]; ok && isAmend && !amend[ev] {
				return nil
			}
			out[ev], amend[ev] = t, isAmend
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

// RollCallDetail is one roll call with everyone's vote.
type RollCallDetail struct {
	ID         model.ID
	EventID    model.ID
	DocumentID model.ID
	Number     string
	DocType    string
	Title      string
	ShortTitle string
	Department string
	Date       model.Date
	BodyName   string
	BodySlug   string
	Question   string // the roll call's question, else the motion's text
	Amendment  string // the motion's amendment label, if any
	Result     model.MotionResult
	Votes      []RollCallVoteName
}

// RollCallVoteName is one recorded vote.
type RollCallVoteName struct {
	PersonID model.ID // 0 when the name matched no one
	Name     string   // as the page wrote it
	Value    model.VoteValue
}

// Count counts the detail's votes with value v.
func (rc RollCallDetail) Count(v model.VoteValue) int {
	n := 0
	for _, x := range rc.Votes {
		if x.Value == v {
			n++
		}
	}
	return n
}

// RollCallsBetween returns roll calls dated in [since, until] with every
// vote, oldest first. jurisdictionID 0 means every government; bodySlug ""
// every body.
func (s *Store) RollCallsBetween(ctx context.Context, since, until model.Date, jurisdictionID model.ID, bodySlug string) ([]RollCallDetail, error) {
	args := []any{since.String(), until.String(), jurisdictionID, jurisdictionID, bodySlug, bodySlug}
	var out []RollCallDetail
	idx := map[model.ID]int{}
	err := s.each(ctx, `
		SELECT rc.id, e.id, d.id, d.external_id, d.doc_type, d.title, d.short_title, d.department, e.occurred_on,
			COALESCE(b.name, ''), COALESCE(b.slug, ''),
			CASE WHEN rc.question_raw <> '' THEN rc.question_raw ELSE COALESCE(mo.text_raw, '') END,
			COALESCE(mo.amendment_label, ''), CASE WHEN rc.result <> '' THEN rc.result ELSE COALESCE(mo.result, '') END
		FROM roll_call rc
		JOIN document_event e ON e.id = rc.event_id
		JOIN document d ON d.id = e.document_id
		LEFT JOIN body b ON b.id = e.body_id
		LEFT JOIN motion mo ON mo.id = rc.motion_id
		WHERE e.occurred_on >= ? AND e.occurred_on <= ?
			AND (? = 0 OR d.jurisdiction_id = ?) AND (? = '' OR b.slug = ?)
		ORDER BY e.occurred_on, d.external_id, e.seq, rc.seq, rc.id`, args, func(r *sql.Rows) error {
		var x RollCallDetail
		var on, result string
		if err := r.Scan(&x.ID, &x.EventID, &x.DocumentID, &x.Number, &x.DocType, &x.Title, &x.ShortTitle, &x.Department,
			&on, &x.BodyName, &x.BodySlug, &x.Question, &x.Amendment, &result); err != nil {
			return err
		}
		x.Date, x.Result = dateOf(on), model.MotionResult(result)
		idx[x.ID] = len(out)
		out = append(out, x)
		return nil
	})
	if err != nil || len(out) == 0 {
		return out, err
	}
	ids := make([]model.ID, 0, len(out))
	for _, x := range out {
		ids = append(ids, x.ID)
	}
	for start := 0; start < len(ids); start += 500 {
		end := min(start+500, len(ids))
		chunk := ids[start:end]
		err = s.each(ctx, `SELECT roll_call_id, COALESCE(person_id, 0), name_raw, value FROM vote
			WHERE roll_call_id IN `+inList(len(chunk))+` ORDER BY roll_call_id, rowid`, idArgs(chunk), func(r *sql.Rows) error {
			var rc model.ID
			var v RollCallVoteName
			var value string
			if err := r.Scan(&rc, &v.PersonID, &v.Name, &value); err != nil {
				return err
			}
			v.Value = model.VoteValue(value)
			out[idx[rc]].Votes = append(out[idx[rc]].Votes, v)
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}
