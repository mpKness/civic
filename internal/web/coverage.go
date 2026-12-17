package web

import (
	"net/http"
	"time"

	"github.com/mpKness/civic/internal/store"
)

type rangeJSON struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// coverageJSON tells the UI which dates the data covers. Complete ranges
// come from recorded crawls; activity is what the stored documents span,
// which is all there is when no crawl was recorded.
type coverageJSON struct {
	Complete    []rangeJSON `json:"complete"`
	Gaps        []rangeJSON `json:"gaps"`
	Partial     []rangeJSON `json:"partial"`
	LastCrawled string      `json:"lastCrawled,omitempty"`
	Activity    *rangeJSON  `json:"activity,omitempty"`
	LastFetched string      `json:"lastFetched,omitempty"`
	Documents   int         `json:"documents"`
}

func ranges(rs []store.DateRange) []rangeJSON {
	out := []rangeJSON{}
	for _, r := range rs {
		out = append(out, rangeJSON{From: r.From.String(), To: r.To.String()})
	}
	return out
}

func timeJSON(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

func (s *Server) coverage(w http.ResponseWriter, r *http.Request) {
	council, ok := s.councilParam(w, r)
	if !ok {
		return
	}
	var cf store.CoverageFilter
	if council != nil {
		cf = store.CoverageFilter{JurisdictionID: council.Jurisdiction.ID, Adapters: council.Adapters}
	}
	c, err := s.store.Coverage(r.Context(), cf)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	out := coverageJSON{
		Complete: ranges(c.Complete), Gaps: ranges(c.Gaps), Partial: ranges(c.Partial),
		LastCrawled: timeJSON(c.LastCrawled), LastFetched: timeJSON(c.LastFetched), Documents: c.Documents,
	}
	if !c.Activity.From.IsZero() {
		out.Activity = &rangeJSON{From: c.Activity.From.String(), To: c.Activity.To.String()}
	}
	writeJSON(w, http.StatusOK, out)
}
