package web

import (
	"errors"
	"net/http"
	"sort"
	"strings"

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
	Path      string `json:"path"`
	AgendaURL string `json:"agendaUrl,omitempty"`
	Items     int    `json:"items"`
	RollCalls int    `json:"rollCalls"`
}

type meetingJSON struct {
	meetingSummaryJSON
	Others []meetingSummaryJSON `json:"others"` // other bodies' meetings on the same date
	Agenda []meetingItemJSON    `json:"agenda"`
}

type meetingItemJSON struct {
	Document   string    `json:"document"`
	DocType    string    `json:"docType"`
	Title      string    `json:"title"`
	ShortTitle string    `json:"shortTitle,omitempty"`
	Status     string    `json:"status"`
	StatusRaw  string    `json:"statusRaw"`
	Event      eventJSON `json:"event"`
}

func meetingSummary(m store.MeetingSummary) meetingSummaryJSON {
	return meetingSummaryJSON{
		Date: m.Date.String(), Body: m.BodyName, BodySlug: m.BodySlug, Path: meetingPath(m.Date, m.BodySlug),
		AgendaURL: agendaURL(m.AgendaURL), Items: m.Items, RollCalls: m.RollCalls,
	}
}

func (s *Server) listMeetings(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	f := store.MeetingFilter{Body: q.Get("body")}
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
	ms, more, err := s.store.ListMeetings(r.Context(), f)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	bodies, err := s.store.MeetingBodies(r.Context())
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	out := meetingListJSON{Meetings: []meetingSummaryJSON{}, Bodies: []bodyJSON{}, More: more, Offset: f.Offset, Limit: f.Limit}
	for _, m := range ms {
		out.Meetings = append(out.Meetings, meetingSummary(m))
	}
	for _, b := range bodies {
		out.Bodies = append(out.Bodies, bodyJSON{Name: b.Name, Slug: b.Slug})
	}
	writeJSON(w, http.StatusOK, out)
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
	graphs := map[model.ID]*model.DocumentGraph{}
	for _, it := range items {
		g, ok := graphs[it.DocumentID]
		if !ok {
			if g, err = s.store.LoadDocument(ctx, it.DocumentID); err != nil {
				s.serverError(w, r, err)
				return
			}
			graphs[it.DocumentID] = g
		}
		for _, e := range g.Events {
			if e.Event.ID != it.EventID {
				continue
			}
			d := g.Document
			out.Agenda = append(out.Agenda, meetingItemJSON{
				Document: d.ExternalID, DocType: d.DocType, Title: d.Title, ShortTitle: d.ShortTitle,
				Status: string(d.Status), StatusRaw: d.StatusRaw, Event: eventView(e, names, bodies),
			})
		}
	}
	sort.SliceStable(out.Agenda, func(i, j int) bool {
		return agendaRank(out.Agenda[i].Event.AgendaKind) < agendaRank(out.Agenda[j].Event.AgendaKind)
	})
	writeJSON(w, http.StatusOK, out)
}
