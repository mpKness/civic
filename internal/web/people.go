package web

import (
	"net/http"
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
}

type membershipJSON struct {
	Body     string `json:"body"`
	Role     string `json:"role,omitempty"`
	District string `json:"district,omitempty"`
	Start    string `json:"start,omitempty"`
	End      string `json:"end,omitempty"`
}

type councilorJSON struct {
	councilorSummaryJSON
	Stats voteStatsJSON    `json:"stats"`
	Votes []personVoteJSON `json:"votes"`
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
}

func memberSummary(m store.Member) councilorSummaryJSON {
	out := councilorSummaryJSON{Name: m.Person.DisplayName, Slug: m.Slug, Memberships: []membershipJSON{}, Votes: m.Votes}
	for _, mi := range m.Memberships {
		out.Memberships = append(out.Memberships, membershipJSON{Body: mi.BodyName, Role: mi.Role, District: mi.District, Start: mi.Start.String(), End: mi.End.String()})
	}
	return out
}

func (s *Server) listCouncilors(w http.ResponseWriter, r *http.Request) {
	members, err := s.store.Members(r.Context())
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	out := councilorListJSON{Councilors: []councilorSummaryJSON{}}
	for _, m := range members {
		out.Councilors = append(out.Councilors, memberSummary(m))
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
		}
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
