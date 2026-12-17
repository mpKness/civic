package web

import (
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"github.com/mpKness/civic/internal/geo"
)

// boundaries loads <data>/boundaries.json on first use and again whenever
// `civic boundaries` replaces it, so no restart is needed.
type boundaries struct {
	path string

	mu    sync.Mutex
	mod   time.Time
	size  int64
	index *geo.Index
}

// get returns the current index, or nil when no boundaries were downloaded.
func (b *boundaries) get() (*geo.Index, error) {
	if b.path == "" {
		return nil, nil
	}
	st, err := os.Stat(b.path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.index != nil && st.ModTime().Equal(b.mod) && st.Size() == b.size {
		return b.index, nil
	}
	ix, err := geo.Load(b.path)
	if err != nil {
		return nil, err
	}
	b.index, b.mod, b.size = ix, st.ModTime(), st.Size()
	return ix, nil
}

type locateJSON struct {
	// Available is false until `civic boundaries` has been run.
	Available bool            `json:"available"`
	FetchedAt string          `json:"fetchedAt,omitempty"`
	Layers    []geo.LayerInfo `json:"layers,omitempty"`
	// Areas is set only when lat and lon were given.
	Areas *[]geo.Area `json:"areas,omitempty"`
}

// locate says which districts and neighborhoods a point is in. It is public
// and read-only. The point is used for this one lookup and then forgotten:
// it is not stored, it is not logged (the request log has no query
// string), and it is not sent anywhere else, since the boundaries are local.
//
//	GET /api/locate                 is the lookup available, and from which layers
//	GET /api/locate?lat=..&lon=..   the areas containing the point
func (s *Server) locate(w http.ResponseWriter, r *http.Request) {
	ix, err := s.bounds.get()
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	out := locateJSON{}
	if ix != nil {
		out.Available = true
		out.FetchedAt = ix.FetchedAt.Format(time.RFC3339)
		out.Layers = ix.Layers
	}
	q := r.URL.Query()
	if !q.Has("lat") && !q.Has("lon") {
		writeJSON(w, http.StatusOK, out)
		return
	}
	lat, err1 := strconv.ParseFloat(q.Get("lat"), 64)
	lon, err2 := strconv.ParseFloat(q.Get("lon"), 64)
	p := geo.Point{Lon: lon, Lat: lat}
	if err1 != nil || err2 != nil || !p.Valid() {
		s.badRequest(w, "lat and lon must be decimal degrees")
		return
	}
	if ix == nil {
		writeError(w, http.StatusServiceUnavailable, "district lookup is not set up on this server yet (run civic boundaries)")
		return
	}
	areas := ix.Lookup(p) // never nil, so "no match" is sent as []
	out.Areas = &areas
	writeJSON(w, http.StatusOK, out)
}

func boundariesPath(dataDir string) string {
	if dataDir == "" {
		return ""
	}
	return filepath.Join(dataDir, geo.FileName)
}
