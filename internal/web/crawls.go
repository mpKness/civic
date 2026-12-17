package web

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/mpKness/civic/internal/crawljob"
	"github.com/mpKness/civic/internal/ingest"
	"github.com/mpKness/civic/internal/model"
	"github.com/mpKness/civic/internal/store"
)

type configJSON struct {
	// ReadOnly: controls such as starting crawls are off for this visitor,
	// because they are not signed in or the server is read-only.
	ReadOnly       bool `json:"readOnly"`
	ServerReadOnly bool `json:"serverReadOnly"` // civic serve --read-only
	Admin          bool `json:"admin"`          // signed in as admin
	LoginEnabled   bool `json:"loginEnabled"`   // an admin password is set
}

type crawlRunJSON struct {
	ID         int64              `json:"id"`
	Trigger    string             `json:"trigger"`
	Status     string             `json:"status"`
	StartedAt  string             `json:"startedAt"`
	FinishedAt string             `json:"finishedAt,omitempty"`
	Since      string             `json:"since"`
	Until      string             `json:"until,omitempty"`
	Limit      int                `json:"limit"`
	Testimony  bool               `json:"testimony"`
	Files      bool               `json:"files"`
	Refresh    bool               `json:"refresh"`
	Adapter    string             `json:"adapter"` // "" for every source
	Counts     ingest.CrawlCounts `json:"counts"`
	Queued     int                `json:"queued"`
	Errors     []string           `json:"errors"`
	Unresolved map[string]int     `json:"unresolved"`
	Error      string             `json:"error,omitempty"`
}

type crawlListJSON struct {
	Active  *crawlRunJSON  `json:"active"`
	Runs    []crawlRunJSON `json:"runs"`
	Sources []Source       `json:"sources"`
}

type startCrawlJSON struct {
	Since     string `json:"since"`
	Until     string `json:"until"`
	Limit     int    `json:"limit"`
	Testimony bool   `json:"testimony"`
	Files     bool   `json:"files"`
	Refresh   bool   `json:"refresh"`
	Adapter   string `json:"adapter"`
}

func runJSON(r store.CrawlRun) crawlRunJSON {
	out := crawlRunJSON{
		ID: r.ID, Trigger: r.Trigger, Status: r.Status, StartedAt: stamp(r.StartedAt), FinishedAt: stamp(r.FinishedAt),
		Since: r.Since.String(), Until: r.Until.String(), Limit: r.Limit, Testimony: r.Testimony, Files: r.Files, Refresh: r.Refresh,
		Adapter: r.Adapter,
		Counts: ingest.CrawlCounts{IndexPages: r.IndexPages, Documents: r.Documents, Agendas: r.Agendas, Testimony: r.TestimonyItems,
			Files: r.FilesFetched, FromCache: r.FromCache, Errors: len(r.Errors)},
		Errors: nonNil(r.Errors), Unresolved: r.Unresolved, Error: r.Error,
	}
	if out.Unresolved == nil {
		out.Unresolved = map[string]int{}
	}
	return out
}

func activeJSON(st crawljob.Status) crawlRunJSON {
	out := runJSON(st.Run)
	out.Counts, out.Queued = st.Counts, st.Queued
	return out
}

func stamp(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

func (s *Server) config(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.configFor(s.isAdmin(r)))
}

func (s *Server) configFor(admin bool) configJSON {
	return configJSON{ReadOnly: s.readOnly() || !admin, ServerReadOnly: s.readOnly(), Admin: admin, LoginEnabled: s.password != nil}
}

func (s *Server) readOnly() bool { return s.crawls == nil }

func (s *Server) listCrawls(w http.ResponseWriter, r *http.Request) {
	runs, err := s.store.CrawlRuns(r.Context(), 50)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	out := crawlListJSON{Runs: []crawlRunJSON{}, Sources: nonNil(s.sources)}
	var activeID model.ID
	if s.crawls != nil {
		if st, ok := s.crawls.Active(); ok {
			a := activeJSON(st)
			out.Active, activeID = &a, st.Run.ID
		}
	}
	for _, run := range runs {
		if run.ID == activeID {
			out.Runs = append(out.Runs, *out.Active)
			continue
		}
		out.Runs = append(out.Runs, runJSON(run))
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) getCrawl(w http.ResponseWriter, r *http.Request) {
	id, ok := s.crawlID(w, r)
	if !ok {
		return
	}
	if s.crawls != nil {
		if st, ok := s.crawls.Active(); ok && st.Run.ID == id {
			writeJSON(w, http.StatusOK, activeJSON(st))
			return
		}
	}
	run, err := s.store.CrawlRunByID(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "no such crawl")
		return
	}
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, runJSON(run))
}

func (s *Server) startCrawl(w http.ResponseWriter, r *http.Request) {
	if s.readOnly() {
		writeError(w, http.StatusForbidden, "this server is read-only")
		return
	}
	var in startCrawlJSON
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil {
		s.badRequest(w, "invalid JSON: "+err.Error())
		return
	}
	p := crawljob.Params{Limit: in.Limit, Testimony: in.Testimony, Files: in.Files, Refresh: in.Refresh, Adapter: in.Adapter}
	if !s.knownSource(p.Adapter) {
		s.badRequest(w, "unknown source "+strconv.Quote(p.Adapter))
		return
	}
	var err error
	if p.Since, err = model.ParseDate(in.Since); err != nil {
		s.badRequest(w, "since must be a date (YYYY-MM-DD)")
		return
	}
	if p.Until, err = optDate(in.Until); err != nil {
		s.badRequest(w, "until must be a date (YYYY-MM-DD)")
		return
	}
	run, err := s.crawls.Start(p)
	switch {
	case errors.Is(err, crawljob.ErrBusy):
		writeError(w, http.StatusConflict, err.Error())
		return
	case err != nil && p.Validate() != nil:
		s.badRequest(w, err.Error())
		return
	case err != nil:
		s.serverError(w, r, err)
		return
	}
	s.log.Info("crawl started from the web UI", "id", run.ID, "since", p.Since, "until", p.Until, "limit", p.Limit)
	w.Header().Set("Location", fmt.Sprintf("/api/crawls/%d", run.ID))
	writeJSON(w, http.StatusAccepted, runJSON(run))
}

func (s *Server) cancelCrawl(w http.ResponseWriter, r *http.Request) {
	if s.readOnly() {
		writeError(w, http.StatusForbidden, "this server is read-only")
		return
	}
	id, ok := s.crawlID(w, r)
	if !ok {
		return
	}
	if err := s.crawls.Cancel(id); err != nil {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]string{"status": "cancelling"})
}

// crawlEvents streams a run's progress as server-sent events. Recent events
// are replayed first, so a page opened mid-crawl shows the log so far. A run
// that is not active gets a single "done" event.
func (s *Server) crawlEvents(w http.ResponseWriter, r *http.Request) {
	id, ok := s.crawlID(w, r)
	if !ok {
		return
	}
	var recent []crawljob.Event
	var events <-chan crawljob.Event
	var unsubscribe func()
	active := false
	if s.crawls != nil {
		recent, events, unsubscribe, active = s.crawls.Watch(id)
	}
	if !active {
		run, err := s.store.CrawlRunByID(r.Context(), id)
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "no such crawl")
			return
		}
		if err != nil {
			s.serverError(w, r, err)
			return
		}
		recent = []crawljob.Event{{Type: "done", Counts: runJSON(run).Counts}}
	} else {
		defer unsubscribe()
	}

	rc := http.NewResponseController(w)
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	if err := rc.Flush(); err != nil { // send headers now, even with no events yet
		return
	}

	send := func(e crawljob.Event) bool {
		b, err := json.Marshal(e)
		if err != nil {
			return false
		}
		if _, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", e.Type, b); err != nil {
			return false
		}
		return rc.Flush() == nil
	}
	for _, e := range recent {
		if !send(e) {
			return
		}
	}
	if !active {
		return
	}
	ping := time.NewTicker(20 * time.Second)
	defer ping.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case e, ok := <-events:
			if !ok {
				return
			}
			if !send(e) {
				return
			}
		case <-ping.C:
			if _, err := fmt.Fprint(w, ": ping\n\n"); err != nil || rc.Flush() != nil {
				return
			}
		}
	}
}

func (s *Server) crawlID(w http.ResponseWriter, r *http.Request) (model.ID, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusNotFound, "no such crawl")
		return 0, false
	}
	return id, true
}
