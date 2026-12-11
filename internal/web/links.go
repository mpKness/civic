package web

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"github.com/mpKness/civic/internal/model"
	"github.com/mpKness/civic/internal/store"
)

// Links between documents: suggested by the system, decided by a person.

type linkJSON struct {
	ID        model.ID `json:"id"`
	Kind      string   `json:"kind"`
	Status    string   `json:"status"`
	Origin    string   `json:"origin"` // reference, similar, manual
	Evidence  string   `json:"evidence"`
	Score     float64  `json:"score"`
	Symmetric bool     `json:"symmetric"`
	From      linkEnd  `json:"from"`
	To        linkEnd  `json:"to"`
	DecidedAt string   `json:"decidedAt,omitempty"`
}

type linkEnd struct {
	Number  string `json:"number"`
	Title   string `json:"title,omitempty"`
	DocType string `json:"docType,omitempty"`
	Stored  bool   `json:"stored"`        // has a page in this app
	URL     string `json:"url,omitempty"` // source page when not stored
}

type linkListJSON struct {
	Links  []linkJSON     `json:"links"`
	Counts map[string]int `json:"counts"`
	Kinds  []string       `json:"kinds"`
	More   bool           `json:"more"`
	Offset int            `json:"offset"`
	Limit  int            `json:"limit"`
}

func linkView(l store.LinkView) linkJSON {
	out := linkJSON{ID: l.ID, Kind: l.Kind, Status: l.Status, Origin: l.Origin, Evidence: l.Evidence, Score: l.Score,
		Symmetric: store.Symmetric(l.Kind),
		From:      linkEnd{Number: l.FromNumber, Title: l.FromTitle, DocType: l.FromType, Stored: true},
		To:        linkEnd{Number: l.ToNumber, Title: l.ToTitle, DocType: l.ToType, Stored: l.Stored, URL: httpURL(l.ToURL)},
	}
	if !l.DecidedAt.IsZero() {
		out.DecidedAt = l.DecidedAt.UTC().Format("2006-01-02T15:04:05Z")
	}
	return out
}

// GET /api/links?status=suggested|approved|rejected|all&offset=&limit=
func (s *Server) listLinks(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	status := q.Get("status")
	switch status {
	case "":
		status = store.LinkSuggested
	case "all":
		status = ""
	case store.LinkSuggested, store.LinkApproved, store.LinkRejected:
	default:
		s.badRequest(w, "status must be suggested, approved, rejected or all")
		return
	}
	if status != store.LinkApproved && !s.isAdmin(r) {
		s.needAdmin(w)
		return
	}
	offset, _ := strconv.Atoi(q.Get("offset"))
	limit, _ := strconv.Atoi(q.Get("limit"))
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	ls, err := s.store.Links(r.Context(), store.LinkFilter{Status: status, Limit: limit + 1, Offset: max(0, offset)})
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	counts, err := s.store.LinkCounts(r.Context())
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	out := linkListJSON{Links: []linkJSON{}, Counts: counts, Kinds: store.LinkKinds, Offset: max(0, offset), Limit: limit}
	if len(ls) > limit {
		out.More, ls = true, ls[:limit]
	}
	for _, l := range ls {
		out.Links = append(out.Links, linkView(l))
	}
	writeJSON(w, http.StatusOK, out)
}

type decideLinkJSON struct {
	Status string `json:"status"`         // approved, rejected, suggested (undo)
	Kind   string `json:"kind,omitempty"` // change the type while deciding
}

// POST /api/links/{id} {"status":"approved","kind":"companion"}
func (s *Server) decideLink(w http.ResponseWriter, r *http.Request) {
	if s.readOnly() {
		writeError(w, http.StatusForbidden, "this server is read-only")
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		s.badRequest(w, "bad link id")
		return
	}
	var in decideLinkJSON
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil {
		s.badRequest(w, "invalid JSON: "+err.Error())
		return
	}
	switch err := s.store.DecideLink(r.Context(), id, in.Status, in.Kind, "web"); {
	case errors.Is(err, store.ErrBadLink):
		s.badRequest(w, err.Error())
		return
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, "no such link")
		return
	case err != nil:
		s.serverError(w, r, err)
		return
	}
	ls, err := s.store.Links(r.Context(), store.LinkFilter{ID: id})
	if err != nil || len(ls) == 0 {
		s.serverError(w, r, errors.Join(err, errors.New("link vanished")))
		return
	}
	writeJSON(w, http.StatusOK, linkView(ls[0]))
}

// documentLinks returns a document's links for the document page: approved
// ones for everyone, and suggested ones too for the admin.
func (s *Server) documentLinks(r *http.Request, docID model.ID) ([]linkJSON, error) {
	admin := s.isAdmin(r)
	ls, err := s.store.Links(r.Context(), store.LinkFilter{Document: docID})
	if err != nil {
		return nil, err
	}
	out := []linkJSON{}
	for _, l := range ls {
		if l.Status == store.LinkApproved || (admin && l.Status == store.LinkSuggested) {
			out = append(out, linkView(l))
		}
	}
	return out, nil
}
