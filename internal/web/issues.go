package web

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"github.com/mpKness/civic/internal/model"
	"github.com/mpKness/civic/internal/store"
)

// Issues: groups of documents on one matter, suggested by the system and
// approved, renamed, merged or rejected by a person.

type issueJSON struct {
	ID        model.ID          `json:"id"`
	Slug      string            `json:"slug"`
	Title     string            `json:"title"`
	Summary   string            `json:"summary"`
	Status    string            `json:"status"`
	Origin    string            `json:"origin"`
	Evidence  string            `json:"evidence,omitempty"`
	FirstDate string            `json:"firstDate,omitempty"`
	LastDate  string            `json:"lastDate,omitempty"`
	Documents []issueMemberJSON `json:"documents"`
	Timeline  []timelineJSON    `json:"timeline,omitempty"`
	Glance    *issueGlanceJSON  `json:"glance,omitempty"`
	// Searches are those the issue watches for new documents; admin only.
	Searches []issueSearchJSON `json:"searches,omitempty"`
}

type issueMemberJSON struct {
	Number    string `json:"number"`
	Title     string `json:"title"`
	DocType   string `json:"docType"`
	Status    string `json:"status"` // approved, or suggested as an addition
	Evidence  string `json:"evidence,omitempty"`
	FirstDate string `json:"firstDate,omitempty"`
	LastDate  string `json:"lastDate,omitempty"`
	memberGlanceJSON
}

type timelineJSON struct {
	Date      string `json:"date"`
	Number    string `json:"number"`
	Title     string `json:"title"`
	Body      string `json:"body,omitempty"`
	Action    string `json:"action"`
	ActionRaw string `json:"actionRaw"`
	Meeting   string `json:"meeting,omitempty"` // UI path of the meeting page
	Outcome   string `json:"outcome"`
	Label     string `json:"outcomeLabel"`
}

// issueView shows v. Documents only suggested for it are left out unless
// the viewer is the admin.
func issueView(v store.IssueView, admin bool) issueJSON {
	out := issueJSON{ID: v.ID, Slug: v.Slug, Title: v.Title, Summary: v.Summary, Status: v.Status, Origin: v.Origin,
		Evidence: v.Evidence, FirstDate: v.FirstDate.String(), LastDate: v.LastDate.String(), Documents: []issueMemberJSON{}}
	for _, m := range v.Members {
		if m.Status != store.IssueApproved && !admin {
			continue
		}
		out.Documents = append(out.Documents, issueMemberJSON{Number: m.Number, Title: m.Title, DocType: m.DocType, Status: m.Status,
			Evidence: m.Evidence, FirstDate: m.FirstDate.String(), LastDate: m.LastDate.String()})
	}
	return out
}

// GET /api/issues?status=suggested|approved|all
//
// Without a status the admin gets suggested and approved issues, and
// everyone else approved ones only.
func (s *Server) listIssues(w http.ResponseWriter, r *http.Request) {
	admin := s.isAdmin(r)
	status := r.URL.Query().Get("status")
	if !admin {
		if status != "" && status != store.IssueApproved {
			s.needAdmin(w)
			return
		}
		status = store.IssueApproved
	}
	switch status {
	case "all":
		status = ""
	case "", store.IssueSuggested, store.IssueApproved:
	default:
		s.badRequest(w, "status must be suggested, approved or all")
		return
	}
	is, err := s.store.Issues(r.Context(), status)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	out := struct {
		Issues []issueJSON `json:"issues"`
	}{Issues: []issueJSON{}}
	for _, v := range is {
		iv := issueView(v, admin)
		if v.Status == store.IssueApproved {
			tl, err := s.store.IssueTimeline(r.Context(), v.ID)
			if err != nil {
				s.serverError(w, r, err)
				return
			}
			g, members, err := s.issueGlance(r, v, tl, false)
			if err != nil {
				s.serverError(w, r, err)
				return
			}
			iv.Glance = &g
			attachMembers(&iv, members)
		}
		out.Issues = append(out.Issues, iv)
	}
	writeJSON(w, http.StatusOK, out)
}

// GET /api/issues/{slug}
func (s *Server) getIssue(w http.ResponseWriter, r *http.Request) {
	v, err := s.store.IssueBySlug(r.Context(), r.PathValue("slug"))
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "no such issue")
		return
	}
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	if v.Status != store.IssueApproved && !s.isAdmin(r) {
		writeError(w, http.StatusNotFound, "no such issue")
		return
	}
	s.writeIssue(w, r, v)
}

func (s *Server) writeIssue(w http.ResponseWriter, r *http.Request, v *store.IssueView) {
	tl, err := s.store.IssueTimeline(r.Context(), v.ID)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	admin := s.isAdmin(r)
	out := issueView(*v, admin)
	shown := map[string]bool{}
	for _, d := range out.Documents {
		shown[d.Number] = true
	}
	out.Timeline = []timelineJSON{}
	for _, t := range tl {
		if !shown[t.Number] {
			continue // a document only suggested for this issue
		}
		e := timelineJSON{Date: t.Date.String(), Number: t.Number, Title: t.Title, Body: t.Body, Action: t.Action, ActionRaw: t.ActionRaw}
		e.Outcome, e.Label = outcomeOf(model.EventAction(t.Action))
		if !t.MeetingDate.IsZero() && t.BodySlug != "" {
			e.Meeting = "/meetings/" + t.MeetingDate.String() + "/" + t.BodySlug
		}
		out.Timeline = append(out.Timeline, e)
	}
	g, members, err := s.issueGlance(r, *v, tl, true)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	out.Glance = &g
	if admin {
		if out.Searches, err = s.issueSearches(r, v.ID); err != nil {
			s.serverError(w, r, err)
			return
		}
	}
	attachMembers(&out, members)
	writeJSON(w, http.StatusOK, out)
}

func attachMembers(iv *issueJSON, members map[string]*memberGlanceJSON) {
	for i := range iv.Documents {
		if mg := members[iv.Documents[i].Number]; mg != nil {
			iv.Documents[i].memberGlanceJSON = *mg
		}
	}
}

type issueChangeJSON struct {
	Status  string  `json:"status,omitempty"` // approved, rejected
	Title   string  `json:"title,omitempty"`
	Summary *string `json:"summary,omitempty"`
}

type issueCreateJSON struct {
	Title     string   `json:"title"`
	Documents []string `json:"documents"` // document numbers
	// LeftOut are results shown while picking and not picked; they are
	// never suggested for the issue.
	LeftOut []string `json:"leftOut,omitempty"`
	// Search, when set, is watched for new documents to suggest.
	Search *issueSearchJSON `json:"search,omitempty"`
}

type issueMemberChangeJSON struct {
	Number string `json:"number"`
	Status string `json:"status"` // approved (add), rejected (remove)
}

type issueMergeJSON struct {
	From model.ID `json:"from"`
}

func (s *Server) decodeWrite(w http.ResponseWriter, r *http.Request, v any) bool {
	if s.readOnly() {
		writeError(w, http.StatusForbidden, "this server is read-only")
		return false
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		s.badRequest(w, "invalid JSON: "+err.Error())
		return false
	}
	return true
}

func (s *Server) issueID(w http.ResponseWriter, r *http.Request) (model.ID, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		s.badRequest(w, "bad issue id")
		return 0, false
	}
	return id, true
}

// issueResult answers a change with the issue as it now is.
func (s *Server) issueResult(w http.ResponseWriter, r *http.Request, id model.ID, err error) {
	switch {
	case errors.Is(err, store.ErrBadIssue):
		s.badRequest(w, err.Error())
		return
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, "no such issue or document")
		return
	case err != nil:
		s.serverError(w, r, err)
		return
	}
	v, err := s.store.IssueBySlug(r.Context(), strconv.FormatInt(id, 10))
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	if v.Status != store.IssueApproved && !s.isAdmin(r) {
		writeError(w, http.StatusNotFound, "no such issue")
		return
	}
	s.writeIssue(w, r, v)
}

// POST /api/issues {"title":"...","documents":["2026-311"],"search":{"q":"..."}}
func (s *Server) createIssue(w http.ResponseWriter, r *http.Request) {
	var in issueCreateJSON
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
	id, err := s.store.CreateIssueFromSearch(r.Context(), in.Title, ids, search)
	if err == nil {
		err = s.store.PassOver(r.Context(), id, out)
	}
	s.issueResult(w, r, id, err)
}

// POST /api/issues/{id} {"status":"approved","title":"...","summary":"..."}
func (s *Server) changeIssue(w http.ResponseWriter, r *http.Request) {
	id, ok := s.issueID(w, r)
	if !ok {
		return
	}
	var in issueChangeJSON
	if !s.decodeWrite(w, r, &in) {
		return
	}
	err := s.store.DecideIssue(r.Context(), id, store.IssueDecision{Status: in.Status, Title: in.Title, Summary: in.Summary})
	if err == nil && in.Status == store.IssueRejected {
		writeJSON(w, http.StatusOK, map[string]string{"status": store.IssueRejected})
		return
	}
	s.issueResult(w, r, id, err)
}

// POST /api/issues/{id}/documents {"number":"2026-312","status":"approved"}
func (s *Server) changeIssueMember(w http.ResponseWriter, r *http.Request) {
	id, ok := s.issueID(w, r)
	if !ok {
		return
	}
	var in issueMemberChangeJSON
	if !s.decodeWrite(w, r, &in) {
		return
	}
	docID, ok := s.documentID(w, r, in.Number)
	if !ok {
		return
	}
	s.issueResult(w, r, id, s.store.SetIssueMember(r.Context(), id, docID, in.Status))
}

// POST /api/issues/{id}/merge {"from": 12}
func (s *Server) mergeIssue(w http.ResponseWriter, r *http.Request) {
	id, ok := s.issueID(w, r)
	if !ok {
		return
	}
	var in issueMergeJSON
	if !s.decodeWrite(w, r, &in) {
		return
	}
	s.issueResult(w, r, id, s.store.MergeIssues(r.Context(), id, in.From))
}

// POST /api/issues/{id}/delete
func (s *Server) deleteIssue(w http.ResponseWriter, r *http.Request) {
	id, ok := s.issueID(w, r)
	if !ok {
		return
	}
	if s.readOnly() {
		writeError(w, http.StatusForbidden, "this server is read-only")
		return
	}
	switch err := s.store.DeleteIssue(r.Context(), id); {
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, "no such issue")
	case err != nil:
		s.serverError(w, r, err)
	default:
		writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
	}
}

func (s *Server) documentID(w http.ResponseWriter, r *http.Request, number string) (model.ID, bool) {
	ids, err := s.store.FindDocuments(r.Context(), number)
	if err != nil {
		s.serverError(w, r, err)
		return 0, false
	}
	if len(ids) == 0 {
		writeError(w, http.StatusNotFound, "no document "+strconv.Quote(number))
		return 0, false
	}
	return ids[0], true
}
