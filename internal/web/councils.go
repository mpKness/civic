package web

import (
	"net/http"
	"strconv"

	"github.com/mpKness/civic/internal/store"
)

type councilJSON struct {
	Slug         string   `json:"slug"`         // the council body's slug, used as ?council=
	Name         string   `json:"name"`         // e.g. "City Council"
	Jurisdiction string   `json:"jurisdiction"` // e.g. "City of Portland, Oregon"
	Kind         string   `json:"kind"`         // city, regional, ...
	Adapters     []string `json:"adapters"`     // adapters that feed it, for crawls
}

// listCouncils lists the councils the UI can switch between.
func (s *Server) listCouncils(w http.ResponseWriter, r *http.Request) {
	cs, err := s.store.Councils(r.Context())
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	out := struct {
		Councils []councilJSON `json:"councils"`
	}{Councils: []councilJSON{}}
	for _, c := range cs {
		out.Councils = append(out.Councils, councilJSON{Slug: c.Body.Slug, Name: c.Body.Name,
			Jurisdiction: c.Jurisdiction.Name, Kind: c.Jurisdiction.Kind, Adapters: nonNil(c.Adapters)})
	}
	writeJSON(w, http.StatusOK, out)
}

// councilParam reads ?council=<body slug>. It returns nil when the request
// names none (every council), and writes a 400 and returns ok=false when the
// name is unknown.
func (s *Server) councilParam(w http.ResponseWriter, r *http.Request) (c *store.Council, ok bool) {
	slug := r.URL.Query().Get("council")
	if slug == "" {
		return nil, true
	}
	cs, err := s.store.Councils(r.Context())
	if err != nil {
		s.serverError(w, r, err)
		return nil, false
	}
	for i := range cs {
		if cs[i].Body.Slug == slug {
			return &cs[i], true
		}
	}
	s.badRequest(w, "no council "+strconv.Quote(slug))
	return nil, false
}

// onCouncil keeps the members who sat on c; nil keeps all.
func onCouncil(members []store.Member, c *store.Council) []store.Member {
	if c == nil {
		return members
	}
	var out []store.Member
	for _, m := range members {
		for _, mi := range m.Memberships {
			if mi.BodyID == c.Body.ID {
				out = append(out, m)
				break
			}
		}
	}
	return out
}

// councilSlugs maps jurisdiction IDs to their council's slug, so list rows
// can say which council they belong to. Errors leave the map empty: the
// label is a nicety.
func (s *Server) councilSlugs(r *http.Request) map[int64]string {
	out := map[int64]string{}
	cs, err := s.store.Councils(r.Context())
	if err != nil {
		return out
	}
	for _, c := range cs {
		out[c.Jurisdiction.ID] = c.Body.Slug
	}
	return out
}

func jurisdictionOf(c *store.Council) int64 {
	if c == nil {
		return 0
	}
	return c.Jurisdiction.ID
}

// Source is an adapter crawls can be limited to.
type Source struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// knownSource reports whether id is "" (every source) or a configured one.
// A server configured without sources accepts only "".
func (s *Server) knownSource(id string) bool {
	if id == "" {
		return true
	}
	for _, src := range s.sources {
		if src.ID == id {
			return true
		}
	}
	return false
}
