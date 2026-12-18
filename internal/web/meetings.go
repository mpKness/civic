package web

import (
	"errors"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/mpKness/civic/internal/model"
	"github.com/mpKness/civic/internal/store"
)

type meetingListJSON struct {
	Meetings []meetingSummaryJSON `json:"meetings"`
	Bodies   []bodyJSON           `json:"bodies"` // bodies with meetings, for the filter
	More     bool                 `json:"more"`
	Offset   int                  `json:"offset"`
	Limit    int                  `json:"limit"`
}

type bodyJSON struct {
	Name string `json:"name"`
	Slug string `json:"slug"`
}

type meetingSummaryJSON struct {
	Date      string `json:"date"`
	Body      string `json:"body"`
	BodySlug  string `json:"bodySlug"`
	Council   string `json:"council,omitempty"` // council (body slug) of the meeting's jurisdiction
	Path      string `json:"path"`
	AgendaURL string `json:"agendaUrl,omitempty"`
	Items     int    `json:"items"`
	RollCalls int    `json:"rollCalls"`
	// From the agenda, when it has been fetched.
	AgendaItems int    `json:"agendaItems"`
	StartsAt    string `json:"startsAt,omitempty"` // RFC 3339
	Status      string `json:"status,omitempty"`
	// With ?preview=N: the first N agenda items.
	Preview []previewItemJSON `json:"preview,omitempty"`
	// Outcomes counts the documents heard by outcome bucket (see outcomeOf).
	Outcomes map[string]int `json:"outcomes,omitempty"`
}

type previewItemJSON struct {
	Document string     `json:"document,omitempty"` // stored document's number, for a link
	Number   string     `json:"number,omitempty"`   // document number as the agenda gives it
	DocType  string     `json:"docType,omitempty"`
	Title    string     `json:"title"`
	Section  string     `json:"section,omitempty"`
	Topic    *topicJSON `json:"topic,omitempty"`
}

type meetingJSON struct {
	meetingSummaryJSON
	Others   []meetingSummaryJSON `json:"others"` // other bodies' meetings on the same date
	Agenda   []meetingItemJSON    `json:"agenda"`
	Ordered  bool                 `json:"ordered"` // agenda is in the source's own order
	Sessions []sessionJSON        `json:"sessions"`
	// Attendance lists who voted at the meeting, from its roll calls.
	Attendance []attendanceJSON `json:"attendance"`
	CloseVotes []closeVoteJSON  `json:"closeVotes"`
	RollCallsN int              `json:"rollCallCount"`
}

// attendanceJSON is one person's attendance as the roll calls record it:
// present when they cast any vote other than absent or excused.
type attendanceJSON struct {
	Name     string `json:"name"`
	Slug     string `json:"slug,omitempty"`
	Short    string `json:"short"`
	District string `json:"district,omitempty"`
	Present  bool   `json:"present"`
	Photo    string `json:"photo,omitempty"`
}

type sessionJSON struct {
	StartsAt string `json:"startsAt,omitempty"`
	Status   string `json:"status,omitempty"`
}

type meetingItemJSON struct {
	Document       string     `json:"document,omitempty"` // stored document's number; empty if not fetched
	DocumentNumber string     `json:"documentNumber,omitempty"`
	SourceURL      string     `json:"sourceUrl,omitempty"` // the document on the source site
	DocType        string     `json:"docType,omitempty"`
	Title          string     `json:"title"`
	ShortTitle     string     `json:"shortTitle,omitempty"`
	Status         string     `json:"status,omitempty"`
	StatusRaw      string     `json:"statusRaw,omitempty"`
	Number         string     `json:"number,omitempty"` // agenda item number
	Section        string     `json:"section,omitempty"`
	Session        int        `json:"session"` // index into sessions
	TimeRequested  string     `json:"timeRequested,omitempty"`
	Note           string     `json:"note,omitempty"`
	Disposition    string     `json:"disposition,omitempty"`
	Event          *eventJSON `json:"event,omitempty"`
	Topic          *topicJSON `json:"topic,omitempty"`
	Emergency      bool       `json:"emergency,omitempty"`
	Summary        string     `json:"summary,omitempty"`
}

func meetingSummary(m store.MeetingSummary) meetingSummaryJSON {
	return meetingSummaryJSON{
		Date: m.Date.String(), Body: m.BodyName, BodySlug: m.BodySlug, Path: meetingPath(m.Date, m.BodySlug),
		AgendaURL: agendaURL(m.AgendaURL), Items: m.Items, RollCalls: m.RollCalls,
		AgendaItems: m.AgendaItems, StartsAt: rfc3339(m.StartsAt), Status: m.Status,
	}
}

func rfc3339(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

func (s *Server) listMeetings(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	council, ok := s.councilParam(w, r)
	if !ok {
		return
	}
	f := store.MeetingFilter{Body: q.Get("body"), JurisdictionID: jurisdictionOf(council)}
	var err error
	if f.Since, err = optDate(q.Get("since")); err != nil {
		s.badRequest(w, "since: "+err.Error())
		return
	}
	if f.Until, err = optDate(q.Get("until")); err != nil {
		s.badRequest(w, "until: "+err.Error())
		return
	}
	if f.Limit, err = optInt(q.Get("limit"), 50); err != nil || f.Limit < 1 || f.Limit > 200 {
		s.badRequest(w, "limit must be 1 to 200")
		return
	}
	if f.Offset, err = optInt(q.Get("offset"), 0); err != nil || f.Offset < 0 {
		s.badRequest(w, "offset must be 0 or more")
		return
	}
	switch q.Get("order") {
	case "", "desc":
	case "asc":
		f.Ascending = true
	default:
		s.badRequest(w, "order must be asc or desc")
		return
	}
	preview, err := optInt(q.Get("preview"), 0)
	if err != nil || preview < 0 || preview > 50 {
		s.badRequest(w, "preview must be 0 to 50")
		return
	}
	ms, more, err := s.store.ListMeetings(r.Context(), f)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	bodies, err := s.store.MeetingBodies(r.Context(), jurisdictionOf(council))
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	out := meetingListJSON{Meetings: []meetingSummaryJSON{}, Bodies: []bodyJSON{}, More: more, Offset: f.Offset, Limit: f.Limit}
	councils := s.councilSlugs(r)
	var outcomes map[string]map[string]int
	if len(ms) > 0 {
		lo, hi := ms[0].Date, ms[0].Date
		for _, m := range ms {
			if m.Date.Before(lo) {
				lo = m.Date
			}
			if hi.Before(m.Date) {
				hi = m.Date
			}
		}
		acts, err := s.store.ActivityBetween(r.Context(), lo, hi, jurisdictionOf(council), f.Body)
		if err != nil {
			s.serverError(w, r, err)
			return
		}
		outcomes = meetingOutcomes(acts)
	}
	for _, m := range ms {
		sum := meetingSummary(m)
		sum.Council = councils[m.JurisdictionID]
		sum.Outcomes = outcomes[meetingKey(m.Date, m.BodySlug)]
		if preview > 0 {
			if sum.Preview, err = s.agendaPreview(r, m, preview); err != nil {
				s.serverError(w, r, err)
				return
			}
		}
		out.Meetings = append(out.Meetings, sum)
	}
	for _, b := range bodies {
		out.Bodies = append(out.Bodies, bodyJSON{Name: b.Name, Slug: b.Slug})
	}
	writeJSON(w, http.StatusOK, out)
}

// agendaPreview returns up to n of a meeting's items: its agenda's document
// items when the agenda is out, else the documents scheduled for it.
func (s *Server) agendaPreview(r *http.Request, m store.MeetingSummary, n int) ([]previewItemJSON, error) {
	var out []previewItemJSON
	if m.AgendaItems == 0 && m.Items > 0 {
		items, err := s.store.MeetingItems(r.Context(), m.Date, m.BodyID)
		if err != nil {
			return nil, err
		}
		for _, it := range items {
			if len(out) == n {
				break
			}
			g, err := s.store.LoadDocument(r.Context(), it.DocumentID)
			if err != nil {
				return nil, err
			}
			d := g.Document
			_, clean := emergencyTitle(d.DocType, firstNonEmpty(d.ShortTitle, d.Title))
			out = append(out, previewItemJSON{Document: d.ExternalID, Number: d.ExternalID, DocType: d.DocType,
				Title: firstNonEmpty(d.ShortTitle, d.Title), Section: it.AgendaKind, Topic: topicOf(d.Department, clean)})
		}
	}
	if m.AgendaItems > 0 {
		entries, err := s.store.MeetingAgenda(r.Context(), m.Date, m.BodyID)
		if err != nil {
			return nil, err
		}
		for _, e := range entries {
			if len(out) == n {
				break
			}
			if e.Item.DocumentURL == "" {
				continue // procedural items: approvals, updates
			}
			_, clean := emergencyTitle(e.Item.DocType, e.Item.Title)
			out = append(out, previewItemJSON{Document: e.DocExternalID, Number: e.Item.DocumentNumber,
				DocType: e.Item.DocType, Title: e.Item.Title, Section: e.Item.Section, Topic: topicOf("", clean)})
		}
	}
	return out, nil
}

// agendaRank orders agenda sections the way council agendas list them. The
// source's own item order isn't recorded, so items within a section are
// ordered by document number.
func agendaRank(kind string) int {
	k := strings.ToLower(kind)
	switch {
	case strings.Contains(k, "communication"):
		return 0
	case strings.Contains(k, "time certain"):
		return 1
	case strings.Contains(k, "consent"):
		return 2
	case strings.Contains(k, "regular"):
		return 3
	}
	return 4
}

func (s *Server) getMeeting(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	date, err := model.ParseDate(r.PathValue("date"))
	if err != nil {
		writeError(w, http.StatusNotFound, "no such meeting")
		return
	}
	m, err := s.store.Meeting(ctx, date, r.PathValue("body"))
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "no such meeting")
		return
	}
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	items, err := s.store.MeetingItems(ctx, date, m.BodyID)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	names, err := s.store.PersonNames(ctx)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	bodies, err := s.store.Bodies(ctx)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	out := meetingJSON{meetingSummaryJSON: meetingSummary(m), Others: []meetingSummaryJSON{}, Agenda: []meetingItemJSON{}}
	sameDay, _, err := s.store.ListMeetings(ctx, store.MeetingFilter{Since: date, Until: date, Limit: 50})
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	for _, o := range sameDay {
		if o.BodyID != m.BodyID {
			out.Others = append(out.Others, meetingSummary(o))
		}
	}
	agenda, err := s.store.MeetingAgenda(ctx, date, m.BodyID)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	out.Sessions = []sessionJSON{}
	graphs := map[model.ID]*model.DocumentGraph{}
	load := func(id model.ID) (*model.DocumentGraph, error) {
		if g, ok := graphs[id]; ok {
			return g, nil
		}
		g, err := s.store.LoadDocument(ctx, id)
		graphs[id] = g
		return g, err
	}
	// The documents' own histories hold the votes; an agenda item finds its
	// event by the item ID the history links to, else by document.
	used := map[model.ID]bool{}
	events := map[model.ID]model.EventGraph{}
	for _, it := range items {
		g, err := load(it.DocumentID)
		if err != nil {
			s.serverError(w, r, err)
			return
		}
		for _, e := range g.Events {
			if e.Event.ID == it.EventID {
				events[it.EventID] = e
			}
		}
	}
	findEvent := func(docID model.ID, itemRef string) (model.EventGraph, bool) {
		var fallback model.ID
		for _, it := range items {
			if it.DocumentID != docID || used[it.EventID] {
				continue
			}
			if itemRef != "" && events[it.EventID].Event.AgendaItemRef == itemRef {
				fallback = it.EventID
				break
			}
			if fallback == 0 {
				fallback = it.EventID
			}
		}
		if fallback == 0 {
			return model.EventGraph{}, false
		}
		used[fallback] = true
		return events[fallback], true
	}
	session := -1
	var lastStart string
	for i, e := range agenda {
		if st := rfc3339(e.StartsAt); i == 0 || st != lastStart {
			session++
			lastStart = st
			out.Sessions = append(out.Sessions, sessionJSON{StartsAt: st, Status: e.SessionStatus})
		}
		it := meetingItemJSON{
			DocumentNumber: e.Item.DocumentNumber, SourceURL: e.Item.DocumentURL, DocType: e.Item.DocType, Title: e.Item.Title,
			Number: e.Item.Number, Section: e.Item.Section, Session: session, TimeRequested: e.Item.TimeRequested,
			Note: e.Item.Note, Disposition: e.Item.Disposition,
		}
		if e.DocumentID != 0 {
			g, err := load(e.DocumentID)
			if err != nil {
				s.serverError(w, r, err)
				return
			}
			d := g.Document
			it.Document, it.DocType, it.Title, it.ShortTitle = d.ExternalID, d.DocType, d.Title, d.ShortTitle
			it.Status, it.StatusRaw = string(d.Status), d.StatusRaw
			it.Summary = d.Summary
			if ev, ok := findEvent(e.DocumentID, e.Item.ExternalID); ok {
				v := eventView(ev, names, bodies)
				it.Event = &v
			}
		}
		out.Agenda = append(out.Agenda, it)
	}
	out.Ordered = len(agenda) > 0
	// Documents heard but not on the fetched agenda (or no agenda fetched):
	// grouped by section, by document number within each.
	var rest []meetingItemJSON
	for _, it := range items {
		if used[it.EventID] {
			continue
		}
		g, _ := load(it.DocumentID)
		e := events[it.EventID]
		d := g.Document
		v := eventView(e, names, bodies)
		rest = append(rest, meetingItemJSON{
			Document: d.ExternalID, DocumentNumber: d.ExternalID, DocType: d.DocType, Title: d.Title, ShortTitle: d.ShortTitle,
			Status: string(d.Status), StatusRaw: d.StatusRaw, Section: e.Event.AgendaKind, Session: max(session, 0), Event: &v,
		})
	}
	sort.SliceStable(rest, func(i, j int) bool {
		return agendaRank(rest[i].Section) < agendaRank(rest[j].Section)
	})
	out.Agenda = append(out.Agenda, rest...)
	for i := range out.Agenda {
		it := &out.Agenda[i]
		dept := ""
		for _, g := range graphs {
			if g != nil && g.Document.ExternalID == it.Document && it.Document != "" {
				dept = g.Document.Department
			}
		}
		var clean string
		it.Emergency, clean = emergencyTitle(it.DocType, it.Title)
		it.Topic = topicOf(dept, clean)
	}

	acts, err := s.store.ActivityBetween(ctx, date, date, 0, m.BodySlug)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	out.Outcomes = meetingOutcomes(acts)[meetingKey(date, m.BodySlug)]
	rcs, err := s.store.RollCallsBetween(ctx, date, date, 0, m.BodySlug)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	out.RollCallsN = len(rcs)
	members, err := s.store.Members(ctx)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	slugs := map[model.ID]string{}
	for _, mb := range members {
		slugs[mb.Person.ID] = mb.Slug
	}
	out.CloseVotes = closeVotes(rcs, slugs)
	out.Attendance = attendance(rcs, members, s.photoPaths(r))
	writeJSON(w, http.StatusOK, out)
}

func firstNonEmpty(ss ...string) string {
	for _, s := range ss {
		if s != "" {
			return s
		}
	}
	return ""
}

// attendance works out who was there from a meeting's roll calls, in council
// order (by district).
func attendance(rcs []store.RollCallDetail, members []store.Member, photos map[string]string) []attendanceJSON {
	present := map[model.ID]bool{}
	seen := map[model.ID]bool{}
	for _, rc := range rcs {
		for _, v := range rc.Votes {
			if v.PersonID == 0 {
				continue
			}
			seen[v.PersonID] = true
			if v.Value != model.VoteAbsent && v.Value != model.VoteExcused {
				present[v.PersonID] = true
			}
		}
	}
	out := []attendanceJSON{}
	for _, m := range councilOrder(members) {
		if !seen[m.Person.ID] {
			continue
		}
		a := attendanceJSON{Name: m.Person.DisplayName, Slug: m.Slug, Short: shortName(m.Person), Present: present[m.Person.ID], Photo: photos[m.Slug]}
		if len(m.Memberships) > 0 {
			a.District = m.Memberships[0].District
		}
		out = append(out, a)
	}
	return out
}

// shortName is a person's family name, from the sort name.
func shortName(p model.Person) string {
	if family, _, ok := strings.Cut(p.SortName, ","); ok {
		return strings.TrimSpace(family)
	}
	return p.DisplayName
}
