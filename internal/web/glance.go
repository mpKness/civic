package web

import (
	"net/http"
	"sort"
	"time"
	_ "time/tzdata" // "today" is Portland's date, whatever the server's zone

	"github.com/mpKness/civic/internal/model"
	"github.com/mpKness/civic/internal/store"
)

// local is the councils' time zone: every council civic follows is in the
// Portland area.
var local = func() *time.Location {
	if loc, err := time.LoadLocation("America/Los_Angeles"); err == nil {
		return loc
	}
	return time.UTC
}()

// now is replaced in tests.
var now = time.Now

// today is the current date in Portland.
func today() model.Date {
	t := now().In(local)
	return model.Date{Year: t.Year(), Month: t.Month(), Day: t.Day()}
}

// Outcome buckets group the many ways a history entry can end into a few
// plain words. They come from the action the source recorded, never from a
// tally.
const (
	outcomePassed    = "passed"    // passed, adopted, accepted
	outcomeFailed    = "failed"    // failed
	outcomeDelayed   = "delayed"   // continued to a later meeting
	outcomeAdvanced  = "advanced"  // passed to second reading
	outcomeReferred  = "referred"  // sent to a committee or the council
	outcomeWithdrawn = "withdrawn" // withdrawn
	outcomeHeard     = "heard"     // heard, introduced, placed on file: no decision
)

// outcomeOf returns the bucket for a history entry's action, and the word
// to show for it.
func outcomeOf(a model.EventAction) (key, label string) {
	switch a {
	case model.ActionPassed:
		return outcomePassed, "Passed"
	case model.ActionAdopted:
		return outcomePassed, "Adopted"
	case model.ActionAccepted:
		return outcomePassed, "Accepted"
	case model.ActionFailed:
		return outcomeFailed, "Failed"
	case model.ActionContinued:
		return outcomeDelayed, "Continued"
	case model.ActionAmended:
		return outcomeDelayed, "Amended"
	case model.ActionPassedToSecondReading:
		return outcomeAdvanced, "To second reading"
	case model.ActionReferred:
		return outcomeReferred, "Referred"
	case model.ActionWithdrawn:
		return outcomeWithdrawn, "Withdrawn"
	case model.ActionPlacedOnFile:
		return outcomeHeard, "Placed on file"
	case model.ActionIntroduced:
		return outcomeHeard, "Introduced"
	}
	return outcomeHeard, "Heard"
}

// tallyJSON counts one roll call's votes. The result is the source's own,
// when it states one.
type tallyJSON struct {
	Yes    int    `json:"yes"`
	No     int    `json:"no"`
	Absent int    `json:"absent"`
	Other  int    `json:"other"`
	Result string `json:"result,omitempty"`
	Date   string `json:"date,omitempty"`
}

func tallyOf(t *store.Tally, date model.Date) *tallyJSON {
	if t == nil || t.Yes+t.No+t.Absent+t.Other == 0 {
		return nil
	}
	out := &tallyJSON{Yes: t.Yes, No: t.No, Absent: t.Absent, Other: t.Other, Result: string(t.Result)}
	if !date.IsZero() {
		out.Date = date.String()
	}
	return out
}

// glanceFields are the at-a-glance fields shared by document rows.
type glanceFields struct {
	Topic         *topicJSON `json:"topic,omitempty"`
	Emergency     bool       `json:"emergency,omitempty"`
	CleanTitle    string     `json:"cleanTitle,omitempty"` // title without the emergency mark
	Department    string     `json:"department,omitempty"`
	Summary       string     `json:"summary,omitempty"`
	Tally         *tallyJSON `json:"tally,omitempty"` // latest main roll call
	FirstHeard    string     `json:"firstHeard,omitempty"`
	Next          string     `json:"next,omitempty"` // next scheduled date
	SecondReading bool       `json:"secondReading,omitempty"`
	Districts     []string   `json:"districts,omitempty"` // council districts (approved links)
}

func glanceOf(docType, title, shortTitle string, g *store.Glance) glanceFields {
	var out glanceFields
	e, clean := emergencyTitle(docType, title)
	out.Emergency = e
	if clean != title {
		out.CleanTitle = clean
	}
	if g == nil {
		out.Topic = topicOf("", firstNonEmpty(shortTitle, title))
		return out
	}
	out.Topic = topicOf(g.Department, clean)
	out.Department, out.Summary = g.Department, g.Summary
	out.Tally = tallyOf(g.Tally, g.TallyDate)
	if !g.FirstHeard.IsZero() {
		out.FirstHeard = g.FirstHeard.String()
	}
	if !g.NextDate.IsZero() {
		out.Next = g.NextDate.String()
	}
	out.SecondReading, out.Districts = g.SecondReading, g.Districts
	return out
}

// ---- The week: /api/week ----

type weekJSON struct {
	Since    string            `json:"since"`
	Until    string            `json:"until"`
	Today    string            `json:"today"`
	Meetings []weekMeetingJSON `json:"meetings"`
	// Decisions are the history entries in the week, latest first, one per
	// document per meeting.
	Decisions  []decisionJSON  `json:"decisions"`
	Counts     map[string]int  `json:"counts"` // decisions by outcome bucket
	CloseVotes []closeVoteJSON `json:"closeVotes"`
	// New counts documents first heard this week; NewItems lists them.
	New      int              `json:"new"`
	NewItems []decisionJSON   `json:"newItems"`
	Topics   []topicCountJSON `json:"topics"`
	// Next is the next meeting after today with an agenda or scheduled
	// documents; nil when none is known.
	Next      *meetingSummaryJSON `json:"next,omitempty"`
	Previous  string              `json:"previous"`            // start of the week before
	Following string              `json:"following,omitempty"` // start of the week after, unless that is in the future
}

type weekMeetingJSON struct {
	meetingSummaryJSON
	Outcomes map[string]int `json:"outcomes"`
}

type decisionJSON struct {
	Document   string     `json:"document"`
	DocType    string     `json:"docType,omitempty"`
	Title      string     `json:"title"`
	ShortTitle string     `json:"shortTitle,omitempty"`
	Topic      *topicJSON `json:"topic,omitempty"`
	Emergency  bool       `json:"emergency,omitempty"`
	Summary    string     `json:"summary,omitempty"`
	Date       string     `json:"date"`
	Body       string     `json:"body"`
	Meeting    string     `json:"meeting,omitempty"` // UI path
	Outcome    string     `json:"outcome"`
	Label      string     `json:"label"`     // plain word for the outcome
	ActionRaw  string     `json:"actionRaw"` // the source's wording
	Tally      *tallyJSON `json:"tally,omitempty"`
	Council    string     `json:"council,omitempty"`
}

type closeVoteJSON struct {
	Document  string     `json:"document"`
	Title     string     `json:"title"`
	Topic     *topicJSON `json:"topic,omitempty"`
	Date      string     `json:"date"`
	Body      string     `json:"body"`
	Meeting   string     `json:"meeting,omitempty"`
	Question  string     `json:"question,omitempty"`
	Amendment string     `json:"amendment,omitempty"`
	Result    string     `json:"result,omitempty"`
	Yes       []nameJSON `json:"yes"`
	No        []nameJSON `json:"no"`
	Absent    int        `json:"absent"`
}

type topicCountJSON struct {
	topicJSON
	Count int `json:"count"`
}

// weekStart is the Monday on or before d.
func weekStart(d model.Date) model.Date {
	t := d.Time()
	off := (int(t.Weekday()) + 6) % 7
	return dateFromTime(t.AddDate(0, 0, -off))
}

func dateFromTime(t time.Time) model.Date {
	return model.Date{Year: t.Year(), Month: t.Month(), Day: t.Day()}
}

func addDays(d model.Date, n int) model.Date { return dateFromTime(d.Time().AddDate(0, 0, n)) }

// closeMargin: a split roll call decided by this many votes or fewer is
// "close".
const closeMargin = 2

func (s *Server) week(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	council, ok := s.councilParam(w, r)
	if !ok {
		return
	}
	jur := jurisdictionOf(council)
	now := today()
	start := weekStart(now)
	if v := r.URL.Query().Get("start"); v != "" {
		d, err := optDate(v)
		if err != nil {
			s.badRequest(w, "start: "+err.Error())
			return
		}
		start = weekStart(d)
	}
	end := addDays(start, 6)
	out := weekJSON{
		Since: start.String(), Until: end.String(), Today: now.String(),
		Meetings: []weekMeetingJSON{}, Decisions: []decisionJSON{}, Counts: map[string]int{},
		CloseVotes: []closeVoteJSON{}, NewItems: []decisionJSON{}, Topics: []topicCountJSON{},
		Previous: addDays(start, -7).String(),
	}
	if f := addDays(start, 7); f.String() <= now.String() {
		out.Following = f.String()
	}

	ms, _, err := s.store.ListMeetings(ctx, store.MeetingFilter{Since: start, Until: end, JurisdictionID: jur, Limit: 100, Ascending: true})
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	acts, err := s.store.ActivityBetween(ctx, start, end, jur, "")
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	councils := s.councilSlugs(r)
	outcomes := meetingOutcomes(acts)
	for _, m := range ms {
		wm := weekMeetingJSON{meetingSummaryJSON: meetingSummary(m), Outcomes: outcomes[meetingKey(m.Date, m.BodySlug)]}
		wm.Council = councils[m.JurisdictionID]
		if wm.Outcomes == nil {
			wm.Outcomes = map[string]int{}
		}
		out.Meetings = append(out.Meetings, wm)
	}

	topics := map[string]int{}
	for i := len(acts) - 1; i >= 0; i-- {
		a := acts[i]
		if a.Date.String() > now.String() {
			continue // scheduled, not decided
		}
		d := decisionOf(a)
		d.Council = councils[a.JurisdictionID]
		out.Decisions = append(out.Decisions, d)
		out.Counts[d.Outcome]++
		if d.Topic != nil {
			topics[d.Topic.Key]++
		}
		if a.First {
			out.New++
			out.NewItems = append(out.NewItems, d)
		}
	}
	for _, t := range topicLabels() {
		if n := topics[t.Key]; n > 0 {
			out.Topics = append(out.Topics, topicCountJSON{topicJSON: t, Count: n})
		}
	}
	sort.SliceStable(out.Topics, func(i, j int) bool { return out.Topics[i].Count > out.Topics[j].Count })

	rcs, err := s.store.RollCallsBetween(ctx, start, end, jur, "")
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	slugs, err := s.personSlugs(r)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	out.CloseVotes = closeVotes(rcs, slugs)

	// The next meeting with something on it, from today on.
	up, _, err := s.store.ListMeetings(ctx, store.MeetingFilter{Since: addDays(now, 1), JurisdictionID: jur, Limit: 10, Ascending: true})
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	for _, m := range up {
		if (m.AgendaItems > 0 || m.Items > 0) && m.Status == "" {
			nm := meetingSummary(m)
			nm.Council = councils[m.JurisdictionID]
			if p, err := s.agendaPreview(r, m, 6); err == nil {
				nm.Preview = p
			}
			out.Next = &nm
			break
		}
	}
	writeJSON(w, http.StatusOK, out)
}

func meetingKey(d model.Date, body string) string { return d.String() + "/" + body }

// meetingOutcomes counts outcome buckets per meeting, one per document.
func meetingOutcomes(acts []store.Activity) map[string]map[string]int {
	out := map[string]map[string]int{}
	seen := map[string]bool{}
	for _, a := range acts {
		k := meetingKey(a.Date, a.BodySlug)
		key, _ := outcomeOf(a.Action)
		// One per document per meeting: a later entry on the same day wins.
		dk := k + "#" + a.Number
		if seen[dk] {
			continue
		}
		seen[dk] = true
		if out[k] == nil {
			out[k] = map[string]int{}
		}
		out[k][key]++
	}
	return out
}

func decisionOf(a store.Activity) decisionJSON {
	key, label := outcomeOf(a.Action)
	e, clean := emergencyTitle(a.DocType, a.Title)
	d := decisionJSON{
		Document: a.Number, DocType: a.DocType, Title: clean, ShortTitle: a.ShortTitle, Emergency: e,
		Topic: topicOf(a.Department, clean), Summary: a.Summary, Date: a.Date.String(), Body: a.BodyName,
		Outcome: key, Label: label, ActionRaw: a.ActionRaw, Tally: tallyOf(a.Tally, model.Date{}),
	}
	if a.BodySlug != "" {
		d.Meeting = meetingPath(a.Date, a.BodySlug)
	}
	return d
}

// closeVotes keeps split roll calls decided by closeMargin or fewer, closest
// first, then newest.
func closeVotes(rcs []store.RollCallDetail, slugs map[model.ID]string) []closeVoteJSON {
	out := []closeVoteJSON{}
	type ranked struct {
		c      closeVoteJSON
		margin int
		date   string
	}
	var rs []ranked
	for _, rc := range rcs {
		yes, no := rc.Count(model.VoteYes), rc.Count(model.VoteNo)
		if yes == 0 || no == 0 {
			continue
		}
		margin := yes - no
		if margin < 0 {
			margin = -margin
		}
		if margin > closeMargin {
			continue
		}
		_, clean := emergencyTitle(rc.DocType, rc.Title)
		c := closeVoteJSON{
			Document: rc.Number, Title: firstNonEmpty(rc.ShortTitle, clean), Topic: topicOf(rc.Department, clean),
			Date: rc.Date.String(), Body: rc.BodyName, Question: rc.Question, Amendment: rc.Amendment,
			Result: string(rc.Result), Yes: []nameJSON{}, No: []nameJSON{},
		}
		if rc.BodySlug != "" {
			c.Meeting = meetingPath(rc.Date, rc.BodySlug)
		}
		for _, v := range rc.Votes {
			n := nameJSON{Name: v.Name, Slug: slugs[v.PersonID]}
			switch v.Value {
			case model.VoteYes:
				c.Yes = append(c.Yes, n)
			case model.VoteNo:
				c.No = append(c.No, n)
			case model.VoteAbsent, model.VoteExcused:
				c.Absent++
			}
		}
		rs = append(rs, ranked{c, margin, rc.Date.String()})
	}
	sort.SliceStable(rs, func(i, j int) bool {
		if rs[i].margin != rs[j].margin {
			return rs[i].margin < rs[j].margin
		}
		return rs[i].date > rs[j].date
	})
	for _, x := range rs {
		out = append(out, x.c)
	}
	return out
}

// personSlugs maps person IDs to councilor page slugs.
func (s *Server) personSlugs(r *http.Request) (map[model.ID]string, error) {
	ms, err := s.store.Members(r.Context())
	if err != nil {
		return nil, err
	}
	out := make(map[model.ID]string, len(ms))
	for _, m := range ms {
		out[m.Person.ID] = m.Slug
	}
	return out, nil
}
