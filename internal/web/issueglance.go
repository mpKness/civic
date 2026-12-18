package web

import (
	"net/http"
	"sort"

	"github.com/mpKness/civic/internal/model"
	"github.com/mpKness/civic/internal/store"
)

// Issue glance: what an issue card needs to say where the matter stands
// without opening it.

type issueDotJSON struct {
	Date    string `json:"date"`
	Outcome string `json:"outcome"` // the day's most decisive outcome; "scheduled" for future dates
}

type issueGlanceJSON struct {
	Topic   *topicJSON     `json:"topic,omitempty"`
	Dots    []issueDotJSON `json:"dots"`
	Next    string         `json:"next,omitempty"` // next scheduled date
	Settled bool           `json:"settled"`        // every document finally acted on, nothing scheduled
	// Latest is the most recent outcome reached, with its date.
	Latest      string `json:"latest,omitempty"`
	LatestLabel string `json:"latestLabel,omitempty"`
	LatestDate  string `json:"latestDate,omitempty"`
	Meetings    int    `json:"meetings"`   // distinct past meeting dates
	Amendments  int    `json:"amendments"` // across the documents
	// Drivers are who introduced the documents and who moved motions on them.
	IntroducedBy []string   `json:"introducedBy,omitempty"`
	Movers       []nameJSON `json:"movers,omitempty"`
	Districts    []string   `json:"districts,omitempty"`
}

// outcomeRank orders outcomes from most to least decisive, for a day with
// several entries.
var outcomeRank = map[string]int{outcomePassed: 0, outcomeFailed: 1, outcomeWithdrawn: 2, outcomeAdvanced: 3, outcomeReferred: 4, outcomeDelayed: 5, outcomeHeard: 6}

func finalStatus(s model.DocumentStatus) bool {
	switch s {
	case model.StatusPassed, model.StatusFailed, model.StatusWithdrawn, model.StatusPlacedFile:
		return true
	}
	return false
}

// issueGlance builds the glance for an issue from its timeline and its
// approved documents. detail adds the drivers, which need each document's
// full history.
func (s *Server) issueGlance(r *http.Request, v store.IssueView, tl []store.TimelineEntry, detail bool) (issueGlanceJSON, map[string]*memberGlanceJSON, error) {
	out := issueGlanceJSON{Dots: []issueDotJSON{}}
	now := today().String()
	approved := map[string]bool{}
	var ids []model.ID
	for _, m := range v.Members {
		if m.Status == store.IssueApproved {
			approved[m.Number] = true
			ids = append(ids, m.DocumentID)
		}
	}
	byDate := map[string]string{}
	var dates []string
	for _, t := range tl {
		if !approved[t.Number] {
			continue
		}
		d := t.Date.String()
		if d == "" {
			continue
		}
		key, label := outcomeOf(model.EventAction(t.Action))
		if d > now {
			key = "scheduled"
			if out.Next == "" || d < out.Next {
				out.Next = d
			}
		} else if out.LatestDate == "" || d > out.LatestDate || (d == out.LatestDate && outcomeRank[key] < outcomeRank[out.Latest]) {
			out.Latest, out.LatestLabel, out.LatestDate = key, label, d
		}
		prev, ok := byDate[d]
		if !ok {
			dates = append(dates, d)
		}
		if !ok || (prev != "scheduled" && key != "scheduled" && outcomeRank[key] < outcomeRank[prev]) {
			byDate[d] = key
		}
	}
	sort.Strings(dates)
	for _, d := range dates {
		out.Dots = append(out.Dots, issueDotJSON{Date: d, Outcome: byDate[d]})
		if d <= now {
			out.Meetings++
		}
	}

	members := map[string]*memberGlanceJSON{}
	glances, err := s.store.DocumentGlances(r.Context(), ids, today())
	if err != nil {
		return out, nil, err
	}
	topics := map[string]int{}
	var topicOrder []*topicJSON
	districts := map[string]bool{}
	settled := len(ids) > 0
	for _, m := range v.Members {
		if m.Status != store.IssueApproved {
			continue
		}
		g := glances[m.DocumentID]
		mg := &memberGlanceJSON{}
		_, clean := emergencyTitle(m.DocType, m.Title)
		if g != nil {
			mg.Topic = topicOf(g.Department, clean)
			mg.Tally = tallyOf(g.Tally, g.TallyDate)
			if !g.NextDate.IsZero() {
				settled = false
				if out.Next == "" || g.NextDate.String() < out.Next {
					out.Next = g.NextDate.String()
				}
			}
			for _, d := range g.Districts {
				districts[d] = true
			}
		}
		members[m.Number] = mg
		if mg.Topic != nil {
			if topics[mg.Topic.Key] == 0 {
				topicOrder = append(topicOrder, mg.Topic)
			}
			topics[mg.Topic.Key]++
		}
	}
	for _, t := range topicOrder {
		if out.Topic == nil || topics[t.Key] > topics[out.Topic.Key] {
			out.Topic = t
		}
	}
	for d := range districts {
		out.Districts = append(out.Districts, d)
	}
	sort.Strings(out.Districts)

	// Document statuses and, for the issue page, who drove it.
	slugs := map[model.ID]string{}
	if detail {
		var err error
		if slugs, err = s.personSlugs(r); err != nil {
			return out, nil, err
		}
	}
	names, err := s.store.PersonNames(r.Context())
	if err != nil {
		return out, nil, err
	}
	introduced := map[string]bool{}
	moved := map[string]int{}
	movers := map[string]nameJSON{}
	for _, m := range v.Members {
		if m.Status != store.IssueApproved {
			continue
		}
		g, err := s.store.LoadDocument(r.Context(), m.DocumentID)
		if err != nil {
			return out, nil, err
		}
		d := g.Document
		if mg := members[m.Number]; mg != nil {
			mg.DocStatus, mg.DocStatusRaw = string(d.Status), d.StatusRaw
		}
		if !finalStatus(d.Status) {
			settled = false
		}
		out.Amendments += len(g.Amendments)
		if !detail {
			continue
		}
		if d.IntroducedByText != "" && !introduced[d.IntroducedByText] {
			introduced[d.IntroducedByText] = true
			out.IntroducedBy = append(out.IntroducedBy, d.IntroducedByText)
		}
		for _, e := range g.Events {
			for _, mo := range e.Motions {
				if mo.MoverPersonID != 0 {
					n := names[mo.MoverPersonID]
					moved[n]++
					movers[n] = nameJSON{Name: n, Slug: slugs[mo.MoverPersonID]}
				}
			}
		}
	}
	out.Settled = settled && out.Next == ""
	for n := range movers {
		out.Movers = append(out.Movers, movers[n])
	}
	sort.Slice(out.Movers, func(i, j int) bool {
		a, b := out.Movers[i].Name, out.Movers[j].Name
		if moved[a] != moved[b] {
			return moved[a] > moved[b]
		}
		return a < b
	})
	return out, members, nil
}

// memberGlanceJSON adds a document's own status to an issue's member row.
type memberGlanceJSON struct {
	DocStatus    string     `json:"docStatus,omitempty"`
	DocStatusRaw string     `json:"docStatusRaw,omitempty"`
	Topic        *topicJSON `json:"topic,omitempty"`
	Tally        *tallyJSON `json:"tally,omitempty"`
}
