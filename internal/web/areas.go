package web

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"github.com/mpKness/civic/internal/model"
	"github.com/mpKness/civic/internal/store"
)

// Areas of the city a document is about: suggested from the places its page
// names, decided by a person. Only approved ones are public.

type areaJSON struct {
	ID        model.ID `json:"id"`
	Layer     string   `json:"layer"` // council_district, neighborhood, area, citywide
	Name      string   `json:"name"`
	Label     string   `json:"label"` // e.g. "District 3", "Cully"
	Status    string   `json:"status"`
	Origin    string   `json:"origin"` // address, neighborhood, district, area, citywide
	Evidence  string   `json:"evidence"`
	Score     float64  `json:"score"`
	Document  linkEnd  `json:"document"`
	DecidedAt string   `json:"decidedAt,omitempty"`
}

type areaListJSON struct {
	Areas  []areaJSON     `json:"areas"`
	Counts map[string]int `json:"counts"`
	More   bool           `json:"more"`
	Offset int            `json:"offset"`
	Limit  int            `json:"limit"`
}

type placeJSON struct {
	Kind    string `json:"kind"`
	Value   string `json:"value"`
	Text    string `json:"text"`
	Context string `json:"context"`
	InTitle bool   `json:"inTitle,omitempty"`
}

type areaFacetJSON struct {
	Key       string `json:"key"` // layer:name, for ?area=
	Layer     string `json:"layer"`
	Name      string `json:"name"`
	Label     string `json:"label"`
	Documents int    `json:"documents"`
}

func areaLabel(layer, name string) string {
	switch layer {
	case "council_district":
		return "District " + name
	case "citywide":
		return "Citywide"
	}
	return name
}

func areaView(a store.DocumentAreaView) areaJSON {
	out := areaJSON{ID: a.ID, Layer: a.Layer, Name: a.Name, Label: areaLabel(a.Layer, a.Name), Status: a.Status,
		Origin: a.Origin, Evidence: a.Evidence, Score: a.Score,
		Document: linkEnd{Number: a.Number, Title: a.Title, DocType: a.DocType, Stored: true}}
	if !a.DecidedAt.IsZero() {
		out.DecidedAt = a.DecidedAt.UTC().Format("2006-01-02T15:04:05Z")
	}
	return out
}

// GET /api/areas?status=suggested|approved|rejected|all&offset=&limit=
func (s *Server) listAreas(w http.ResponseWriter, r *http.Request) {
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
	as, err := s.store.DocumentAreas(r.Context(), store.AreaFilter{Status: status, Limit: limit + 1, Offset: max(0, offset)})
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	counts, err := s.store.AreaCounts(r.Context())
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	if !s.isAdmin(r) {
		counts = map[string]int{store.LinkApproved: counts[store.LinkApproved]}
	}
	out := areaListJSON{Areas: []areaJSON{}, Counts: counts, Offset: max(0, offset), Limit: limit}
	if len(as) > limit {
		out.More, as = true, as[:limit]
	}
	for _, a := range as {
		out.Areas = append(out.Areas, areaView(a))
	}
	writeJSON(w, http.StatusOK, out)
}

// POST /api/areas/{id} {"status":"approved"}
func (s *Server) decideArea(w http.ResponseWriter, r *http.Request) {
	if s.readOnly() {
		writeError(w, http.StatusForbidden, "this server is read-only")
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		s.badRequest(w, "bad area id")
		return
	}
	var in struct {
		Status string `json:"status"` // approved, rejected, suggested (undo)
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil {
		s.badRequest(w, "invalid JSON: "+err.Error())
		return
	}
	switch err := s.store.DecideArea(r.Context(), id, in.Status, "web"); {
	case errors.Is(err, store.ErrBadLink):
		s.badRequest(w, "status must be approved, rejected or suggested")
		return
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, "no such area link")
		return
	case err != nil:
		s.serverError(w, r, err)
		return
	}
	as, err := s.store.DocumentAreas(r.Context(), store.AreaFilter{ID: id})
	if err != nil || len(as) == 0 {
		s.serverError(w, r, errors.Join(err, errors.New("area link vanished")))
		return
	}
	writeJSON(w, http.StatusOK, areaView(as[0]))
}

// documentAreas returns a document's areas for its page: approved ones for
// everyone, suggested ones too for the admin.
func (s *Server) documentAreas(r *http.Request, docID model.ID) ([]areaJSON, error) {
	admin := s.isAdmin(r)
	as, err := s.store.DocumentAreas(r.Context(), store.AreaFilter{Document: docID})
	if err != nil {
		return nil, err
	}
	out := []areaJSON{}
	for _, a := range as {
		if a.Status == store.LinkApproved || (admin && a.Status == store.LinkSuggested) {
			out = append(out, areaView(a))
		}
	}
	return out, nil
}

func placesView(ps []model.Place) []placeJSON {
	out := []placeJSON{}
	for _, p := range ps {
		out = append(out, placeJSON{Kind: p.Kind, Value: p.Value, Text: p.Text, Context: p.Context, InTitle: p.InTitle})
	}
	return out
}

func areaFacets(fs []store.AreaFacet) []areaFacetJSON {
	out := []areaFacetJSON{}
	for _, f := range fs {
		out = append(out, areaFacetJSON{Key: f.Layer + ":" + f.Name, Layer: f.Layer, Name: f.Name, Label: areaLabel(f.Layer, f.Name), Documents: f.Documents})
	}
	return out
}
