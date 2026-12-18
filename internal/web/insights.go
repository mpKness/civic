package web

import (
	"net/http"
	"sort"
	"strings"

	"github.com/mpKness/civic/internal/model"
	"github.com/mpKness/civic/internal/store"
)

// insightsJSON compares councilors with each other. Like the councilor
// page, it counts what the records say and makes no judgment about it.
type insightsJSON struct {
	Members        []insightMemberJSON `json:"members"`
	RollCalls      int                 `json:"rollCalls"`
	SplitRollCalls int                 `json:"splitRollCalls"` // roll calls with at least one yes and one no
	// Alignment[i][j] is [agreed, both voted] for Members[i] and Members[j]:
	// roll calls where both voted yes or no, and how many of those they
	// voted the same way. Split counts only split roll calls.
	Alignment struct {
		All   [][][2]int `json:"all"`
		Split [][][2]int `json:"split"`
	} `json:"alignment"`
	// UnmatchedSponsors are "Introduced by" names that match no one in the
	// roster, such as the Auditor. They're listed so nothing is dropped silently.
	UnmatchedSponsors []string `json:"unmatchedSponsors"`
}

type insightMemberJSON struct {
	Name      string `json:"name"`
	Slug      string `json:"slug"`
	Short     string `json:"short"` // family name, from the sort name, for tight spaces
	Role      string `json:"role,omitempty"`
	District  string `json:"district,omitempty"`
	RollCalls int    `json:"rollCalls"`
	Yes       int    `json:"yes"`
	No        int    `json:"no"`
	Other     int    `json:"other"` // absent, abstained, excused, recused
	// WithMajority and MajorityOf count yes or no votes in split roll calls
	// that weren't tied: how often this member was on the winning side when
	// the council disagreed.
	WithMajority int             `json:"withMajority"`
	MajorityOf   int             `json:"majorityOf"`
	Sponsorship  sponsorshipJSON `json:"sponsorship"`
	// Last holds this member's latest votes, newest first (yes, no,
	// absent, ...), at most lastVotes of them.
	Last []string `json:"last"`
	// Alone counts roll calls with both yes and no votes where this member
	// was the only yes or the only no.
	Alone int    `json:"alone"`
	Photo string `json:"photo,omitempty"`
}

// lastVotes is how many recent votes insights list per member.
const lastVotes = 10

// sponsorshipJSON counts documents a member introduced, alone or with others.
type sponsorshipJSON struct {
	Lead    int `json:"lead"`    // named first
	Co      int `json:"co"`      // named after someone else
	Passed  int `json:"passed"`  // passed, adopted or accepted
	Amended int `json:"amended"` // amended by the council, whatever the outcome
	Failed  int `json:"failed"`
	Pending int `json:"pending"` // not finally acted on, or status unknown
	// OnFile counts items placed on file, the usual end for presentations
	// and reports, which aren't voted on.
	OnFile int `json:"onFile"`
	Other  int `json:"other"` // withdrawn, referred
}

func (sp *sponsorshipJSON) add(d store.IntroducedDocument, lead bool) {
	if lead {
		sp.Lead++
	} else {
		sp.Co++
	}
	if d.AmendedByBody {
		sp.Amended++
	}
	switch d.Status {
	case model.StatusPassed:
		sp.Passed++
	case model.StatusFailed:
		sp.Failed++
	case model.StatusPending, model.StatusUnknown:
		sp.Pending++
	case model.StatusPlacedFile:
		sp.OnFile++
	default:
		sp.Other++
	}
}

// councilOrder sorts councilors by district, then name, with anyone
// without a district (the mayor) last.
func councilOrder(members []store.Member) []store.Member {
	out := append([]store.Member(nil), members...)
	district := func(m store.Member) string {
		for _, mi := range m.Memberships {
			if mi.District != "" {
				return mi.District
			}
		}
		return "￿"
	}
	sort.SliceStable(out, func(i, j int) bool { return district(out[i]) < district(out[j]) })
	return out
}

func (s *Server) insights(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	q := r.URL.Query()
	council, ok := s.councilParam(w, r)
	if !ok {
		return
	}
	f := store.VoteFilter{JurisdictionID: jurisdictionOf(council)}
	var err error
	if f.Since, err = optDate(q.Get("since")); err != nil {
		s.badRequest(w, "since: "+err.Error())
		return
	}
	if f.Until, err = optDate(q.Get("until")); err != nil {
		s.badRequest(w, "until: "+err.Error())
		return
	}
	all, err := s.store.Members(ctx)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	votes, err := s.store.RollCallVotes(ctx, f)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	docs, err := s.store.IntroducedDocuments(ctx, f)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	out := buildInsights(councilOrder(onCouncil(all, council)), votes, docs)
	photos := s.photoPaths(r)
	for i := range out.Members {
		out.Members[i].Photo = photos[out.Members[i].Slug]
	}
	writeJSON(w, http.StatusOK, out)
}

func buildInsights(members []store.Member, votes []store.RollCallVote, docs []store.IntroducedDocument) insightsJSON {
	idx := map[model.ID]int{}
	out := insightsJSON{Members: []insightMemberJSON{}, UnmatchedSponsors: []string{}}
	for i, m := range members {
		idx[m.Person.ID] = i
		im := insightMemberJSON{Name: m.Person.DisplayName, Slug: m.Slug, Short: m.Person.DisplayName, Last: []string{}}
		if family, _, ok := strings.Cut(m.Person.SortName, ","); ok {
			im.Short = strings.TrimSpace(family)
		}
		if len(m.Memberships) > 0 {
			im.Role, im.District = m.Memberships[0].Role, m.Memberships[0].District
		}
		out.Members = append(out.Members, im)
	}
	n := len(members)
	grid := func() [][][2]int {
		g := make([][][2]int, n)
		for i := range g {
			g[i] = make([][2]int, n)
		}
		return g
	}
	out.Alignment.All, out.Alignment.Split = grid(), grid()
	type dated struct {
		date string
		rc   model.ID
		v    model.VoteValue
	}
	recent := make([][]dated, n)

	for start := 0; start < len(votes); {
		end := start
		for end < len(votes) && votes[end].RollCallID == votes[start].RollCallID {
			end++
		}
		rc := votes[start:end]
		start = end
		yes, no := 0, 0
		for _, v := range rc {
			switch v.Value {
			case model.VoteYes:
				yes++
			case model.VoteNo:
				no++
			}
		}
		split := yes > 0 && no > 0
		out.RollCalls++
		if split {
			out.SplitRollCalls++
		}
		// cast holds the member index and yes-ness of each yes or no vote by
		// a known member.
		type castVote struct {
			i   int
			yes bool
		}
		var cast []castVote
		for _, v := range rc {
			i, ok := idx[v.PersonID]
			if v.PersonID == 0 || !ok {
				continue
			}
			m := &out.Members[i]
			m.RollCalls++
			recent[i] = append(recent[i], dated{v.Date.String(), v.RollCallID, v.Value})
			switch v.Value {
			case model.VoteYes, model.VoteNo:
				isYes := v.Value == model.VoteYes
				if isYes {
					m.Yes++
				} else {
					m.No++
				}
				cast = append(cast, castVote{i, isYes})
				if split && yes != no {
					m.MajorityOf++
					if isYes == (yes > no) {
						m.WithMajority++
					}
				}
			default:
				m.Other++
			}
			if split && ((v.Value == model.VoteYes && yes == 1) || (v.Value == model.VoteNo && no == 1)) {
				m.Alone++
			}
		}
		for a := range cast {
			for b := range cast {
				if a == b {
					continue
				}
				i, j := cast[a].i, cast[b].i
				same := 0
				if cast[a].yes == cast[b].yes {
					same = 1
				}
				out.Alignment.All[i][j][0] += same
				out.Alignment.All[i][j][1]++
				if split {
					out.Alignment.Split[i][j][0] += same
					out.Alignment.Split[i][j][1]++
				}
			}
		}
	}

	for i, ds := range recent {
		sort.Slice(ds, func(a, b int) bool {
			if ds[a].date != ds[b].date {
				return ds[a].date > ds[b].date
			}
			return ds[a].rc > ds[b].rc
		})
		for k := 0; k < len(ds) && k < lastVotes; k++ {
			out.Members[i].Last = append(out.Members[i].Last, string(ds[k].v))
		}
	}

	unmatched := map[string]bool{}
	for _, d := range docs {
		for k, sp := range store.Sponsors(d.IntroducedBy, members) {
			if i, ok := idx[sp.PersonID]; ok && sp.PersonID != 0 {
				out.Members[i].Sponsorship.add(d, k == 0)
			} else if !unmatched[sp.Name] {
				unmatched[sp.Name] = true
				out.UnmatchedSponsors = append(out.UnmatchedSponsors, sp.Name)
			}
		}
	}
	sort.Strings(out.UnmatchedSponsors)
	return out
}
