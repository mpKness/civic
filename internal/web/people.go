package web

import (
	"net/http"
	"slices"
	"strconv"

	"github.com/mpKness/civic/internal/model"
	"github.com/mpKness/civic/internal/store"
)

type councilorListJSON struct {
	Councilors []councilorSummaryJSON `json:"councilors"`
}

type councilorSummaryJSON struct {
	Name        string           `json:"name"`
	Slug        string           `json:"slug"`
	Memberships []membershipJSON `json:"memberships"`
	Votes       int              `json:"votes"`
	Photo       string           `json:"photo,omitempty"` // URL of the stored headshot
}

type membershipJSON struct {
	Body     string `json:"body"`
	BodySlug string `json:"bodySlug"`
	Role     string `json:"role,omitempty"`
	District string `json:"district,omitempty"`
	Start    string `json:"start,omitempty"`
	End      string `json:"end,omitempty"`
}

type councilorJSON struct {
	councilorSummaryJSON
	Stats       voteStatsJSON    `json:"stats"`
	Votes       []personVoteJSON `json:"votes"`
	Sponsored   []sponsoredJSON  `json:"sponsored"`
	PhotoCredit *photoCreditJSON `json:"photoCredit,omitempty"`
}

// sponsoredJSON is a document the councilor is named on as introducing.
type sponsoredJSON struct {
	Document   string           `json:"document"`
	DocType    string           `json:"docType,omitempty"`
	Title      string           `json:"title"`
	Status     string           `json:"status,omitempty"`
	StatusRaw  string           `json:"statusRaw,omitempty"`
	Amended    bool             `json:"amended,omitempty"`
	Lead       bool             `json:"lead"` // named first
	With       []sponsorRefJSON `json:"with"` // the other people named, in order
	FirstHeard string           `json:"firstHeard,omitempty"`
	Topic      *topicJSON       `json:"topic,omitempty"`
}

type sponsorRefJSON struct {
	Name string `json:"name"`
	Slug string `json:"slug,omitempty"` // unset when the name matches no one in the roster
}

// voteStatsJSON summarizes a voting record. It counts what the record says
// and makes no judgment about it.
type voteStatsJSON struct {
	RollCalls int             `json:"rollCalls"`
	Values    []voteCountJSON `json:"values"` // yes, no, absent, ... in that order
	// WithMajority counts yes or no votes on the side that had more yes-or-no
	// votes in that roll call. MajorityOf is how many yes or no votes were
	// cast in roll calls that were not tied.
	WithMajority int `json:"withMajority"`
	MajorityOf   int `json:"majorityOf"`
	Moved        int `json:"moved"`
	Seconded     int `json:"seconded"`
}

type voteCountJSON struct {
	Value string `json:"value"`
	Count int    `json:"count"`
}

type personVoteJSON struct {
	Date         string `json:"date"`
	Body         string `json:"body"`
	Meeting      string `json:"meeting,omitempty"`
	Document     string `json:"document"`
	Title        string `json:"title"`
	Question     string `json:"question,omitempty"`
	Value        string `json:"value"`
	ValueRaw     string `json:"valueRaw"`
	Result       string `json:"result,omitempty"`
	Yes          int    `json:"yes"`
	No           int    `json:"no"`
	WithMajority *bool  `json:"withMajority,omitempty"` // unset for ties and for votes other than yes or no
	// Alone is set when this was the only yes, or the only no, in a roll
	// call that had both.
	Alone     bool       `json:"alone,omitempty"`
	Topic     *topicJSON `json:"topic,omitempty"`
	Amendment string     `json:"amendment,omitempty"`
}

func memberSummary(m store.Member) councilorSummaryJSON {
	out := councilorSummaryJSON{Name: m.Person.DisplayName, Slug: m.Slug, Memberships: []membershipJSON{}, Votes: m.Votes}
	for _, mi := range m.Memberships {
		out.Memberships = append(out.Memberships, membershipJSON{Body: mi.BodyName, BodySlug: mi.BodySlug, Role: mi.Role, District: mi.District, Start: mi.Start.String(), End: mi.End.String()})
	}
	return out
}

func (s *Server) listCouncilors(w http.ResponseWriter, r *http.Request) {
	council, ok := s.councilParam(w, r)
	if !ok {
		return
	}
	members, err := s.store.Members(r.Context())
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	out := councilorListJSON{Councilors: []councilorSummaryJSON{}}
	photos := s.photoPaths(r)
	for _, m := range onCouncil(members, council) {
		ms := memberSummary(m)
		ms.Photo = photos[m.Slug]
		out.Councilors = append(out.Councilors, ms)
	}
	writeJSON(w, http.StatusOK, out)
}

var voteOrder = []model.VoteValue{model.VoteYes, model.VoteNo, model.VoteAbstain, model.VoteRecused, model.VoteExcused, model.VoteAbsent}

func (s *Server) getCouncilor(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	slug := r.PathValue("slug")
	q := r.URL.Query()
	f := store.VoteFilter{Query: q.Get("q")}
	var err error
	if f.Since, err = optDate(q.Get("since")); err != nil {
		s.badRequest(w, "since: "+err.Error())
		return
	}
	if f.Until, err = optDate(q.Get("until")); err != nil {
		s.badRequest(w, "until: "+err.Error())
		return
	}
	members, err := s.store.Members(ctx)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	var m *store.Member
	for i := range members {
		if members[i].Slug == slug {
			m = &members[i]
			break
		}
	}
	if m == nil {
		writeError(w, http.StatusNotFound, "no councilor "+strconv.Quote(slug))
		return
	}
	votes, err := s.store.PersonVotes(ctx, m.Person.ID, f)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	out := councilorJSON{councilorSummaryJSON: memberSummary(*m), Votes: []personVoteJSON{}}
	out.Photo = s.photoPaths(r)[m.Slug]
	if out.Photo != "" {
		out.PhotoCredit = s.photoCredit(r, m.Person.ID)
	}
	if out.Sponsored, err = s.sponsoredBy(r, m.Person.ID, members, f); err != nil {
		s.serverError(w, r, err)
		return
	}
	out.Stats.Moved, out.Stats.Seconded, err = s.store.PersonMotionCounts(ctx, m.Person.ID, f)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	counts := map[model.VoteValue]int{}
	for _, v := range votes {
		pv := personVoteJSON{
			Date: v.Date.String(), Body: v.BodyName, Document: v.DocumentNumber, Title: v.DocumentTitle,
			Question: v.Question, Value: string(v.Value), ValueRaw: v.ValueRaw, Result: string(v.Result), Yes: v.Yes, No: v.No,
			Amendment: v.Amendment,
		}
		_, clean := emergencyTitle(v.DocType, firstNonEmpty(v.ShortTitle, v.DocumentTitle))
		pv.Topic = topicOf(v.Department, clean)
		pv.Alone = v.Yes > 0 && v.No > 0 && ((v.Value == model.VoteNo && v.No == 1) || (v.Value == model.VoteYes && v.Yes == 1))
		if v.ShortTitle != "" {
			pv.Title = v.ShortTitle
		}
		if !v.Date.IsZero() && v.BodySlug != "" {
			pv.Meeting = meetingPath(v.Date, v.BodySlug)
		}
		if (v.Value == model.VoteYes || v.Value == model.VoteNo) && v.Yes != v.No {
			with := (v.Value == model.VoteYes) == (v.Yes > v.No)
			pv.WithMajority = &with
			out.Stats.MajorityOf++
			if with {
				out.Stats.WithMajority++
			}
		}
		counts[v.Value]++
		out.Votes = append(out.Votes, pv)
	}
	out.Stats.RollCalls = len(votes)
	out.Stats.Values = []voteCountJSON{}
	seen := map[model.VoteValue]bool{}
	for _, v := range voteOrder {
		seen[v] = true
		if counts[v] > 0 || v == model.VoteYes || v == model.VoteNo || v == model.VoteAbsent {
			out.Stats.Values = append(out.Stats.Values, voteCountJSON{Value: string(v), Count: counts[v]})
		}
	}
	for v, n := range counts {
		if !seen[v] {
			out.Stats.Values = append(out.Stats.Values, voteCountJSON{Value: string(v), Count: n})
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// sponsoredBy lists the documents whose "Introduced by" line names personID.
func (s *Server) sponsoredBy(r *http.Request, personID model.ID, members []store.Member, f store.VoteFilter) ([]sponsoredJSON, error) {
	docs, err := s.store.IntroducedDocuments(r.Context(), f)
	if err != nil {
		return nil, err
	}
	byID := map[model.ID]store.Member{}
	for _, m := range members {
		byID[m.Person.ID] = m
	}
	out := []sponsoredJSON{}
	for _, d := range docs {
		sps := store.Sponsors(d.IntroducedBy, members)
		pos := slices.IndexFunc(sps, func(sp store.Sponsor) bool { return sp.PersonID == personID })
		if pos < 0 {
			continue
		}
		sj := sponsoredJSON{Document: d.Number, DocType: d.DocType, Title: d.Title, Status: string(d.Status), StatusRaw: d.StatusRaw,
			Amended: d.AmendedByBody, Lead: pos == 0, With: []sponsorRefJSON{}, FirstHeard: d.FirstHeard.String()}
		_, clean := emergencyTitle(d.DocType, d.Title)
		sj.Topic = topicOf(d.Department, clean)
		if d.ShortTitle != "" {
			sj.Title = d.ShortTitle
		}
		for k, sp := range sps {
			if k == pos {
				continue
			}
			if m, ok := byID[sp.PersonID]; ok && sp.PersonID != 0 {
				sj.With = append(sj.With, sponsorRefJSON{Name: m.Person.DisplayName, Slug: m.Slug})
			} else {
				sj.With = append(sj.With, sponsorRefJSON{Name: sp.Name})
			}
		}
		out = append(out, sj)
	}
	return out, nil
}
