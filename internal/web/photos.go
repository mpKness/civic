package web

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/mpKness/civic/internal/model"
	"github.com/mpKness/civic/internal/store"
)

// photoPaths maps councilor slugs to their stored headshot's URL. The
// version parameter changes when the photo does, so browsers can cache it.
func (s *Server) photoPaths(r *http.Request) map[string]string {
	out := map[string]string{}
	pages, err := s.store.PhotoPages(r.Context())
	if err != nil {
		return out
	}
	has := map[model.ID]int64{}
	for _, p := range pages {
		if p.HasPhoto {
			has[p.PersonID] = p.FetchedAt.Unix()
		}
	}
	if len(has) == 0 {
		return out
	}
	ms, err := s.store.Members(r.Context())
	if err != nil {
		return out
	}
	for _, m := range ms {
		if v, ok := has[m.Person.ID]; ok {
			out[m.Slug] = "/api/photos/" + m.Slug + "?v=" + strconv.FormatInt(v, 10)
		}
	}
	return out
}

// photoCredit is the credit and source page shown with a headshot.
type photoCreditJSON struct {
	Credit string `json:"credit,omitempty"`
	Page   string `json:"page,omitempty"`
}

func (s *Server) photoCredit(r *http.Request, personID model.ID) *photoCreditJSON {
	p, err := s.store.PersonPhoto(r.Context(), personID)
	if err != nil {
		return nil
	}
	return &photoCreditJSON{Credit: p.Credit, Page: httpURL(p.PageURL)}
}

// getPhoto serves a councilor's stored headshot.
func (s *Server) getPhoto(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	ms, err := s.store.Members(r.Context())
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	for _, m := range ms {
		if m.Slug != slug {
			continue
		}
		p, err := s.store.PersonPhoto(r.Context(), m.Person.ID)
		if errors.Is(err, store.ErrNotFound) {
			break
		}
		if err != nil {
			s.serverError(w, r, err)
			return
		}
		etag := `"` + strconv.FormatInt(p.FetchedAt.Unix(), 36) + `"`
		w.Header().Set("ETag", etag)
		w.Header().Set("Cache-Control", "public, max-age=86400")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if r.Header.Get("If-None-Match") == etag {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("Content-Type", p.ContentType)
		w.Header().Set("Content-Length", strconv.Itoa(len(p.Data)))
		w.Write(p.Data)
		return
	}
	writeError(w, http.StatusNotFound, "no photo")
}
