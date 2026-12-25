package web

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/mpKness/civic/internal/linking"
	"github.com/mpKness/civic/internal/model"
	"github.com/mpKness/civic/internal/store"
	"github.com/mpKness/civic/internal/topic"
)

// Issues made from a search: the admin picks documents out of the results,
// and the Issue can keep watching the search for new ones.

// issueSearchJSON is a watched search, with the same names as the document
// list's parameters.
type issueSearchJSON struct {
	ID         model.ID `json:"id,omitempty"`
	Q          string   `json:"q"`
	Topic      string   `json:"topic,omitempty"`
	TopicLabel string   `json:"topicLabel,omitempty"` // answers only
	Type       string   `json:"type,omitempty"`
	Area       string   `json:"area,omitempty"` // layer:name
	Council    string   `json:"council,omitempty"`
}

type issueAddJSON struct {
	Documents []string         `json:"documents"`
	LeftOut   []string         `json:"leftOut,omitempty"` // see issueCreateJSON
	Search    *issueSearchJSON `json:"search,omitempty"`
}

type issueSearchEditJSON struct {
	Q string `json:"q"`
}

// parseIssueSearch checks a search sent by the UI. It answers the request
// itself and returns false when the search is bad; nil stays nil.
func (s *Server) parseIssueSearch(w http.ResponseWriter, r *http.Request, in *issueSearchJSON) (*store.IssueSearch, bool) {
	if in == nil {
		return nil, true
	}
	out := &store.IssueSearch{Query: in.Q, Topic: in.Topic, DocType: in.Type}
	if in.Topic != "" && topic.Label(in.Topic) == "" {
		s.badRequest(w, "no topic "+strconv.Quote(in.Topic))
		return nil, false
	}
	if in.Area != "" {
		layer, name, ok := strings.Cut(in.Area, ":")
		if !ok || layer == "" || name == "" {
			s.badRequest(w, "area must be layer:name, e.g. council_district:3")
			return nil, false
		}
		out.AreaLayer, out.AreaName = layer, name
	}
	if in.Council != "" {
		cs, err := s.store.Councils(r.Context())
		if err != nil {
			s.serverError(w, r, err)
			return nil, false
		}
		for i := range cs {
			if cs[i].Body.Slug == in.Council {
				out.JurisdictionID = jurisdictionOf(&cs[i])
			}
		}
		if out.JurisdictionID == 0 {
			s.badRequest(w, "no council "+strconv.Quote(in.Council))
			return nil, false
		}
	}
	return out, true
}

func (s *Server) issueSearches(r *http.Request, issueID model.ID) ([]issueSearchJSON, error) {
	qs, err := s.store.IssueSearches(r.Context(), issueID)
	if err != nil {
		return nil, err
	}
	councils := s.councilSlugs(r)
	out := []issueSearchJSON{}
	for _, q := range qs {
		j := issueSearchJSON{ID: q.ID, Q: q.Query, Topic: q.Topic, TopicLabel: topic.Label(q.Topic), Type: q.DocType, Council: councils[q.JurisdictionID]}
		if q.AreaLayer != "" {
			j.Area = q.AreaLayer + ":" + q.AreaName
		}
		out = append(out, j)
	}
	return out, nil
}

func (s *Server) documentIDs(w http.ResponseWriter, r *http.Request, numbers []string) ([]model.ID, bool) {
	var ids []model.ID
	for _, n := range numbers {
		id, ok := s.documentID(w, r, n)
		if !ok {
			return nil, false
		}
		ids = append(ids, id)
	}
	return ids, true
}

// POST /api/issues/{id}/add {"documents":["2026-311"],"search":{"q":"shelter"}}
//
// Adds several documents, a search to watch, or both.
func (s *Server) addToIssue(w http.ResponseWriter, r *http.Request) {
	id, ok := s.issueID(w, r)
	if !ok {
		return
	}
	var in issueAddJSON
	if !s.decodeWrite(w, r, &in) {
		return
	}
	search, ok := s.parseIssueSearch(w, r, in.Search)
	if !ok {
		return
	}
	ids, ok := s.documentIDs(w, r, in.Documents)
	if !ok {
		return
	}
	out, ok := s.documentIDs(w, r, in.LeftOut)
	if !ok {
		return
	}
	err := s.store.AddToIssue(r.Context(), id, ids, search)
	if err == nil {
		err = s.store.PassOver(r.Context(), id, out)
	}
	s.issueResult(w, r, id, err)
}

// POST /api/issues/{id}/searches/{search} {"q":"shelter OR \"safe rest\""}
func (s *Server) editIssueSearch(w http.ResponseWriter, r *http.Request) {
	id, sid, ok := s.issueSearchIDs(w, r)
	if !ok {
		return
	}
	var in issueSearchEditJSON
	if !s.decodeWrite(w, r, &in) {
		return
	}
	err := s.store.EditIssueSearch(r.Context(), id, sid, in.Q)
	if err == nil {
		err = linking.SuggestFromSearches(r.Context(), s.store, id)
	}
	s.issueResult(w, r, id, err)
}

// POST /api/issues/{id}/searches/{search}/delete
func (s *Server) deleteIssueSearch(w http.ResponseWriter, r *http.Request) {
	id, sid, ok := s.issueSearchIDs(w, r)
	if !ok {
		return
	}
	if s.readOnly() {
		writeError(w, http.StatusForbidden, "this server is read-only")
		return
	}
	s.issueResult(w, r, id, s.store.DeleteIssueSearch(r.Context(), id, sid))
}

func (s *Server) issueSearchIDs(w http.ResponseWriter, r *http.Request) (issue, search model.ID, ok bool) {
	if issue, ok = s.issueID(w, r); !ok {
		return 0, 0, false
	}
	search, err := strconv.ParseInt(r.PathValue("search"), 10, 64)
	if err != nil {
		s.badRequest(w, "bad search id")
		return 0, 0, false
	}
	return issue, search, true
}

type issueAdditionsJSON struct {
	ID        model.ID          `json:"id"`
	Slug      string            `json:"slug"`
	Title     string            `json:"title"`
	Documents []issueMemberJSON `json:"documents"`
}

// GET /api/issue-additions lists the documents suggested for approved
// issues, for the Review page. Admin only.
func (s *Server) listIssueAdditions(w http.ResponseWriter, r *http.Request) {
	is, err := s.store.Issues(r.Context(), store.IssueApproved)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	out := struct {
		Issues []issueAdditionsJSON `json:"issues"`
	}{Issues: []issueAdditionsJSON{}}
	for _, v := range is {
		a := issueAdditionsJSON{ID: v.ID, Slug: v.Slug, Title: v.Title}
		for _, d := range issueView(v, true).Documents {
			if d.Status == store.IssueSuggested {
				a.Documents = append(a.Documents, d)
			}
		}
		if len(a.Documents) > 0 {
			out.Issues = append(out.Issues, a)
		}
	}
	writeJSON(w, http.StatusOK, out)
}

type issueTitleJSON struct {
	ID    model.ID `json:"id"`
	Title string   `json:"title"`
}

// GET /api/issue-titles lists approved issues for a picker, newest activity
// first. Admin only.
func (s *Server) listIssueTitles(w http.ResponseWriter, r *http.Request) {
	is, err := s.store.Issues(r.Context(), store.IssueApproved)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	out := struct {
		Issues []issueTitleJSON `json:"issues"`
	}{Issues: []issueTitleJSON{}}
	for _, v := range is {
		out.Issues = append(out.Issues, issueTitleJSON{ID: v.ID, Title: v.Title})
	}
	writeJSON(w, http.StatusOK, out)
}
