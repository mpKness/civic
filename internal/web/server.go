// Package web serves the civic UI: a JSON API under /api and the Svelte app
// (built from ui/ into dist/ and embedded in the binary) for everything else.
package web

import (
	"embed"
	"encoding/json"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"

	"github.com/mpKness/civic/internal/auth"
	"github.com/mpKness/civic/internal/crawljob"
	"github.com/mpKness/civic/internal/privacy"
	"github.com/mpKness/civic/internal/store"
)

// dist holds the built UI. It always contains a .gitignore so the embed
// pattern matches even before the UI has been built.
//
//go:embed all:dist
var dist embed.FS

// Server handles HTTP requests for the UI and API.
type Server struct {
	store  *store.Store
	policy privacy.Policy
	log    *slog.Logger
	ui     fs.FS
	crawls *crawljob.Manager
	hosts  map[string]bool

	build   BuildInfo
	started time.Time
	dataDir string
	dbPath  string
	disk    diskCache
	bounds  *boundaries

	sources []Source

	password       *auth.Hash
	sessions       *auth.Sessions
	limiter        *auth.Limiter
	clientIPHeader string
}

// Options configure a Server.
type Options struct {
	// Policy decides which testimony names the signed-in admin sees. Everyone
	// else always gets privacy.Default. Defaults to privacy.Default.
	Policy privacy.Policy
	Logger *slog.Logger
	// UI overrides the embedded app (tests, or serving a dev build from disk).
	UI fs.FS
	// Crawls enables starting and cancelling crawls. Nil makes the server
	// read-only.
	Crawls *crawljob.Manager
	// AllowedHosts are extra host names (besides localhost and loopback
	// addresses) that may send requests which change things. This blocks
	// DNS-rebinding attacks from web pages open in the same browser.
	AllowedHosts []string
	// Build is shown on the status page.
	Build BuildInfo
	// DataDir and DBPath let the status page measure storage. Either may be
	// empty.
	DataDir string
	DBPath  string
	// Sources are the adapters crawls can be limited to.
	Sources []Source
	// AdminPassword turns on admin sign-in. Without it nobody can sign in,
	// so crawls, review and the Status page are unavailable.
	AdminPassword *auth.Hash
	// ClientIPHeader names a header, such as X-Forwarded-For, that a proxy
	// in front of the server sets to the client's address. It is used to
	// limit sign-in attempts per client. Empty uses the connection address.
	ClientIPHeader string
}

// New returns a Server reading from st.
func New(st *store.Store, opt Options) *Server {
	s := &Server{store: st, policy: opt.Policy, log: opt.Logger, ui: opt.UI, crawls: opt.Crawls,
		hosts: map[string]bool{"localhost": true}, build: opt.Build, started: time.Now(), dataDir: opt.DataDir, dbPath: opt.DBPath,
		bounds: &boundaries{path: boundariesPath(opt.DataDir)}, password: opt.AdminPassword, sessions: auth.NewSessions(SessionTTL), limiter: auth.NewLimiter(), clientIPHeader: opt.ClientIPHeader, sources: opt.Sources}
	if s.build.GoVersion == "" {
		s.build = ReadBuildInfo(s.build.Version)
	}
	for _, h := range opt.AllowedHosts {
		s.hosts[strings.ToLower(h)] = true
	}
	if s.policy == nil {
		s.policy = privacy.Default{}
	}
	if s.log == nil {
		s.log = slog.New(slog.DiscardHandler)
	}
	if s.ui == nil {
		sub, err := fs.Sub(dist, "dist")
		if err != nil {
			panic(err) // the embed pattern guarantees dist exists
		}
		s.ui = sub
	}
	return s
}

// Handler returns the HTTP handler.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/documents", s.listDocuments)
	mux.HandleFunc("GET /api/documents/{number}", s.getDocument)
	mux.HandleFunc("GET /api/search/related", s.searchRelated)
	mux.HandleFunc("GET /api/search/new", s.searchNew)
	mux.HandleFunc("GET /api/facets", s.facets)
	mux.HandleFunc("GET /api/coverage", s.coverage)
	mux.HandleFunc("GET /api/councils", s.listCouncils)
	mux.HandleFunc("GET /api/councilors", s.listCouncilors)
	mux.HandleFunc("GET /api/councilors/{slug}", s.getCouncilor)
	mux.HandleFunc("GET /api/insights", s.insights)
	mux.HandleFunc("GET /api/week", s.week)
	mux.HandleFunc("GET /api/photos/{slug}", s.getPhoto)
	mux.HandleFunc("GET /api/meetings", s.listMeetings)
	mux.HandleFunc("GET /api/meetings/{date}/{body}", s.getMeeting)
	mux.HandleFunc("GET /api/links", s.listLinks) // non-approved links need admin
	mux.HandleFunc("POST /api/links/{id}", s.adminOnly(s.decideLink))
	mux.HandleFunc("GET /api/areas", s.listAreas) // non-approved areas need admin
	mux.HandleFunc("POST /api/areas/{id}", s.adminOnly(s.decideArea))
	mux.HandleFunc("GET /api/issues", s.listIssues) // non-approved issues need admin
	mux.HandleFunc("POST /api/issues", s.adminOnly(s.createIssue))
	mux.HandleFunc("GET /api/issues/{slug}", s.getIssue)
	mux.HandleFunc("POST /api/issues/{id}", s.adminOnly(s.changeIssue))
	mux.HandleFunc("POST /api/issues/{id}/documents", s.adminOnly(s.changeIssueMember))
	mux.HandleFunc("GET /api/issue-titles", s.adminOnly(s.listIssueTitles))
	mux.HandleFunc("GET /api/issue-additions", s.adminOnly(s.listIssueAdditions))
	mux.HandleFunc("POST /api/issues/{id}/add", s.adminOnly(s.addToIssue))
	mux.HandleFunc("POST /api/issues/{id}/searches/{search}", s.adminOnly(s.editIssueSearch))
	mux.HandleFunc("POST /api/issues/{id}/searches/{search}/delete", s.adminOnly(s.deleteIssueSearch))
	mux.HandleFunc("POST /api/issues/{id}/merge", s.adminOnly(s.mergeIssue))
	mux.HandleFunc("POST /api/issues/{id}/delete", s.adminOnly(s.deleteIssue))
	mux.HandleFunc("GET /api/locate", s.locate)
	mux.HandleFunc("GET /api/config", s.config)
	mux.HandleFunc("POST /api/login", s.login)
	mux.HandleFunc("POST /api/logout", s.logout)
	mux.HandleFunc("GET /api/crawls", s.adminOnly(s.listCrawls))
	mux.HandleFunc("POST /api/crawls", s.adminOnly(s.startCrawl))
	mux.HandleFunc("GET /api/crawls/{id}", s.adminOnly(s.getCrawl))
	mux.HandleFunc("POST /api/crawls/{id}/cancel", s.adminOnly(s.cancelCrawl))
	mux.HandleFunc("GET /api/crawls/{id}/events", s.adminOnly(s.crawlEvents))
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		writeError(w, http.StatusNotFound, "no such API endpoint")
	})
	mux.HandleFunc("GET /api/status", s.adminOnly(s.status))
	mux.HandleFunc("GET /healthz", s.healthz)
	mux.HandleFunc("/", s.app)
	return s.logRequests(securityHeaders(s.guardWrites(mux)))
}

// app serves the built UI. Paths that are not files get index.html, so the
// app's own router can handle deep links like /documents/2026-312.
func (s *Server) app(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	p := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
	if p != "" && p != "index.html" {
		if st, err := fs.Stat(s.ui, p); err == nil && !st.IsDir() {
			if strings.HasPrefix(p, "assets/") {
				// Vite puts a content hash in asset names.
				w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			}
			http.ServeFileFS(w, r, s.ui, p)
			return
		}
		if path.Ext(p) != "" {
			http.NotFound(w, r)
			return
		}
	}
	index, err := fs.ReadFile(s.ui, "index.html")
	if err != nil {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(http.StatusServiceUnavailable)
		w.Write([]byte("The civic UI has not been built into this binary.\nRun `npm ci && npm run build` in ui/, then rebuild civic. The API is available under /api/.\n"))
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Write(index)
}

func securityHeaders(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hd := w.Header()
		hd.Set("X-Content-Type-Options", "nosniff")
		hd.Set("Referrer-Policy", "same-origin")
		hd.Set("X-Frame-Options", "DENY")
		// Only this site may ask for the visitor's location (the district lookup).
		hd.Set("Permissions-Policy", "geolocation=(self), camera=(), microphone=()")
		hd.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data:; style-src 'self' 'unsafe-inline'; frame-ancestors 'none'")
		h.ServeHTTP(w, r)
	})
}

// guardWrites only lets requests that change things (anything but GET and
// HEAD) through when they come from this app's own pages:
//   - they must carry the X-Civic header, which a cross-site form cannot set
//     and a cross-site script cannot send without a CORS preflight, which
//     this server never approves;
//   - Origin and Sec-Fetch-Site, when the browser sends them, must say
//     same-origin;
//   - the Host must be localhost, a loopback address or an allowed host, so a
//     rebound DNS name cannot reach a server on this machine.
func (s *Server) guardWrites(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet || r.Method == http.MethodHead || r.Method == http.MethodOptions {
			h.ServeHTTP(w, r)
			return
		}
		if msg := s.writeRejection(r); msg != "" {
			s.log.Warn("blocked request", "method", r.Method, "path", r.URL.Path, "reason", msg, "origin", r.Header.Get("Origin"), "host", r.Host)
			writeError(w, http.StatusForbidden, msg)
			return
		}
		h.ServeHTTP(w, r)
	})
}

func (s *Server) writeRejection(r *http.Request) string {
	if r.Header.Get("X-Civic") != "1" {
		return "missing X-Civic header"
	}
	switch r.Header.Get("Sec-Fetch-Site") {
	case "", "same-origin", "none":
	default:
		return "cross-site request"
	}
	if o := r.Header.Get("Origin"); o != "" {
		u, err := url.Parse(o)
		if err != nil || !strings.EqualFold(u.Host, r.Host) {
			return "cross-origin request"
		}
	}
	host := r.Host
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	host = strings.ToLower(strings.Trim(host, "[]"))
	if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
		return ""
	}
	if !s.hosts[host] {
		return "host " + host + " is not allowed to make changes (see civic serve --allow-host)"
	}
	return ""
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

// Unwrap lets http.ResponseController reach Flush on the real writer.
func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (w *statusWriter) WriteHeader(code int) {
	w.status = code
	w.ResponseWriter.WriteHeader(code)
}

func (s *Server) logRequests(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		sw := &statusWriter{ResponseWriter: w, status: http.StatusOK}
		h.ServeHTTP(sw, r)
		s.log.Info("request", "method", r.Method, "path", r.URL.Path, "status", sw.status, "dur", time.Since(start).Round(time.Microsecond))
	})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(true)
	enc.Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func (s *Server) badRequest(w http.ResponseWriter, msg string) {
	writeError(w, http.StatusBadRequest, msg)
}

func (s *Server) serverError(w http.ResponseWriter, r *http.Request, err error) {
	s.log.Error("request failed", "path", r.URL.Path, "err", err)
	writeError(w, http.StatusInternalServerError, "internal error")
}
