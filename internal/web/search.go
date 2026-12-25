package web

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/mpKness/civic/internal/store"
)

// relatedLimit caps the related documents shown beside search results.
const relatedLimit = 12

type relatedJSON struct {
	Documents []relatedDocJSON `json:"documents"`
	Issues    []issueHitJSON   `json:"issues"`
}

type relatedDocJSON struct {
	documentSummaryJSON
	Reasons []string `json:"reasons"`
}

type issueHitJSON struct {
	Slug    string `json:"slug"`
	Title   string `json:"title"`
	Summary string `json:"summary,omitempty"`
	Matches int    `json:"matches"` // member documents matching the search
	Members int    `json:"members"`
}

// searchRelated answers GET /api/search/related with the same parameters
// as /api/documents (q required): documents connected to the results by
// approved links, citations or approved Issues, and the approved Issues
// holding results.
func (s *Server) searchRelated(w http.ResponseWriter, r *http.Request) {
	f, _, ok := s.documentFilter(w, r)
	if !ok {
		return
	}
	out := relatedJSON{Documents: []relatedDocJSON{}, Issues: []issueHitJSON{}}
	if strings.TrimSpace(f.Query) == "" {
		writeJSON(w, http.StatusOK, out)
		return
	}
	rel, hits, err := s.store.SearchRelated(r.Context(), f, relatedLimit)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	docs := make([]store.DocumentSummary, 0, len(rel))
	for _, d := range rel {
		docs = append(docs, d.DocumentSummary)
	}
	list, err := s.summariesJSON(r, docs)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	for i, d := range list {
		out.Documents = append(out.Documents, relatedDocJSON{documentSummaryJSON: d, Reasons: rel[i].Reasons})
	}
	for _, h := range hits {
		out.Issues = append(out.Issues, issueHitJSON{Slug: h.Slug, Title: h.Title, Summary: h.Summary, Matches: h.Matches, Members: h.Members})
	}
	writeJSON(w, http.StatusOK, out)
}

type searchNewJSON struct {
	// Latest is a cursor for the newest matching document; send it back as
	// after= to count what arrives later. 0 when nothing matches.
	Latest int64 `json:"latest"`
	// Count is how many matching documents arrived after the after= cursor
	// (0 when none was sent), and New lists up to newListMax of them.
	Count int            `json:"count"`
	New   []newMatchJSON `json:"new"`
}

type newMatchJSON struct {
	Number  string `json:"number"`
	Council string `json:"council,omitempty"`
}

const newListMax = 50

// searchNew answers GET /api/search/new: for a followed search (the same
// parameters as /api/documents) and an after= cursor from an earlier
// answer, how many matching documents have been added since. Followed
// searches live only in the visitor's browser; the server keeps nothing.
func (s *Server) searchNew(w http.ResponseWriter, r *http.Request) {
	f, topic, ok := s.documentFilter(w, r)
	if !ok {
		return
	}
	var after int64
	if v := r.URL.Query().Get("after"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n < 0 {
			s.badRequest(w, "after must be a cursor from an earlier answer")
			return
		}
		after = n
	}
	f.Limit, f.Offset = allRows, 0
	docs, _, err := s.findDocuments(r, f, topic)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	councils := s.councilSlugs(r)
	out := searchNewJSON{New: []newMatchJSON{}}
	for _, d := range docs {
		out.Latest = max(out.Latest, int64(d.ID))
		if after > 0 && int64(d.ID) > after {
			out.Count++
			if len(out.New) < newListMax {
				out.New = append(out.New, newMatchJSON{Number: d.ExternalID, Council: councils[d.JurisdictionID]})
			}
		}
	}
	writeJSON(w, http.StatusOK, out)
}
