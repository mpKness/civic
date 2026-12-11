package web

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mpKness/civic/internal/auth"
	"github.com/mpKness/civic/internal/crawljob"
	"github.com/mpKness/civic/internal/model"
	"github.com/mpKness/civic/internal/privacy"
	"github.com/mpKness/civic/internal/store"
)

const testPassword = "test password 123"

var testHash = sync.OnceValue(func() *auth.Hash {
	h, err := auth.NewHash(testPassword)
	if err != nil {
		panic(err)
	}
	return h
})

// signIn signs in to h and returns the session cookie.
func signIn(t *testing.T, h http.Handler) *http.Cookie {
	t.Helper()
	w := post(t, h, "/api/login", `{"password":"`+testPassword+`"}`, civic)
	if w.Code != 200 {
		t.Fatalf("sign in: %d %s", w.Code, w.Body)
	}
	for _, c := range w.Result().Cookies() {
		if c.Name == sessionCookie {
			return c
		}
	}
	t.Fatal("no session cookie")
	return nil
}

// newAdmin returns a handler for a server with an admin password where
// every request carries a signed-in admin session.
func newAdmin(t *testing.T, st *store.Store, opt Options) http.Handler {
	t.Helper()
	opt.AdminPassword = testHash()
	h := New(st, opt).Handler()
	c := signIn(t, h)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.AddCookie(c)
		h.ServeHTTP(w, r)
	})
}

func getWith(t *testing.T, h http.Handler, path string, c *http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest("GET", path, nil)
	if c != nil {
		r.AddCookie(c)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestLoginFlow(t *testing.T) {
	st := testStore(t)
	m, _ := crawljob.New(&stepCrawler{step: make(chan struct{})}, st)
	defer m.Close()
	h := New(st, Options{UI: testUI, Crawls: m, AdminPassword: testHash()}).Handler()

	var cfg configJSON
	json.Unmarshal(get(t, h, "GET", "/api/config").Body.Bytes(), &cfg)
	if cfg != (configJSON{ReadOnly: true, LoginEnabled: true}) {
		t.Errorf("signed-out config = %+v", cfg)
	}
	if w := post(t, h, "/api/login", `{"password":"nope"}`, civic); w.Code != 401 || len(w.Result().Cookies()) != 0 {
		t.Errorf("wrong password: %d %v", w.Code, w.Result().Cookies())
	}
	// The write guard covers sign-in too.
	if w := post(t, h, "/api/login", `{"password":"`+testPassword+`"}`, map[string]string{"Host": "localhost"}); w.Code != 403 {
		t.Errorf("sign in without X-Civic: %d", w.Code)
	}

	c := signIn(t, h)
	if !c.HttpOnly || c.SameSite != http.SameSiteStrictMode || c.Path != "/" || c.Secure || c.MaxAge <= 0 {
		t.Errorf("cookie = %+v", c)
	}
	json.Unmarshal(getWith(t, h, "/api/config", c).Body.Bytes(), &cfg)
	if cfg != (configJSON{Admin: true, LoginEnabled: true}) {
		t.Errorf("signed-in config = %+v", cfg)
	}
	if w := getWith(t, h, "/api/crawls", c); w.Code != 200 {
		t.Errorf("crawls as admin: %d", w.Code)
	}

	// Signing out ends the session on the server, not just in the browser.
	hdr := map[string]string{"X-Civic": "1", "Host": "localhost", "Cookie": c.Name + "=" + c.Value}
	w := post(t, h, "/api/logout", "", hdr)
	if w.Code != 200 || len(w.Result().Cookies()) != 1 || w.Result().Cookies()[0].MaxAge >= 0 {
		t.Errorf("logout: %d %v", w.Code, w.Result().Cookies())
	}
	if w := getWith(t, h, "/api/crawls", c); w.Code != 401 {
		t.Errorf("crawls after sign-out: %d", w.Code)
	}
}

func TestSecureCookieBehindHTTPS(t *testing.T) {
	h := New(testStore(t), Options{UI: testUI, AdminPassword: testHash()}).Handler()
	hdr := map[string]string{"X-Civic": "1", "Host": "localhost", "X-Forwarded-Proto": "https"}
	w := post(t, h, "/api/login", `{"password":"`+testPassword+`"}`, hdr)
	if c := w.Result().Cookies(); w.Code != 200 || len(c) != 1 || !c[0].Secure {
		t.Errorf("cookie over https: %d %+v", w.Code, c)
	}
}

func TestLoginRateLimit(t *testing.T) {
	h := New(testStore(t), Options{UI: testUI, AdminPassword: testHash(), ClientIPHeader: "X-Forwarded-For"}).Handler()
	from := func(ip string) map[string]string {
		return map[string]string{"X-Civic": "1", "Host": "localhost", "X-Forwarded-For": "1.1.1.1, " + ip}
	}
	for i := range 5 {
		if w := post(t, h, "/api/login", `{"password":"guess"}`, from("10.0.0.1")); w.Code != 401 {
			t.Fatalf("attempt %d: %d", i+1, w.Code)
		}
	}
	w := post(t, h, "/api/login", `{"password":"`+testPassword+`"}`, from("10.0.0.1"))
	if w.Code != 429 || w.Header().Get("Retry-After") == "" {
		t.Errorf("6th attempt: %d %q", w.Code, w.Header().Get("Retry-After"))
	}
	// Another client is not locked out.
	if w := post(t, h, "/api/login", `{"password":"`+testPassword+`"}`, from("10.0.0.2")); w.Code != 200 {
		t.Errorf("other client: %d", w.Code)
	}
}

func TestNoPasswordMeansNoAdmin(t *testing.T) {
	st := testStore(t)
	m, _ := crawljob.New(&stepCrawler{step: make(chan struct{})}, st)
	defer m.Close()
	h := New(st, Options{UI: testUI, Crawls: m}).Handler()
	if w := post(t, h, "/api/login", `{"password":""}`, civic); w.Code != 403 {
		t.Errorf("login without a password set: %d", w.Code)
	}
	if w := post(t, h, "/api/crawls", `{"since":"2026-11-01"}`, civic); w.Code != 403 {
		t.Errorf("start crawl: %d", w.Code)
	}
}

func TestAdminOnlyEndpoints(t *testing.T) {
	st := testStore(t)
	m, _ := crawljob.New(&stepCrawler{step: make(chan struct{})}, st)
	defer m.Close()
	h := New(st, Options{UI: testUI, Crawls: m, AdminPassword: testHash()}).Handler()
	for _, p := range []string{"/api/crawls", "/api/crawls/1", "/api/crawls/1/events", "/api/status",
		"/api/links", "/api/links?status=suggested", "/api/links?status=all", "/api/issues?status=suggested", "/api/issues?status=all"} {
		if w := get(t, h, "GET", p); w.Code != 401 {
			t.Errorf("GET %s signed out: %d", p, w.Code)
		}
	}
	for _, p := range []string{"/api/crawls", "/api/crawls/1/cancel", "/api/links/1", "/api/issues", "/api/issues/1",
		"/api/issues/1/documents", "/api/issues/1/merge", "/api/issues/1/delete"} {
		if w := post(t, h, p, `{}`, civic); w.Code != 401 {
			t.Errorf("POST %s signed out: %d", p, w.Code)
		}
	}
	for _, p := range []string{"/healthz", "/api/documents", "/api/documents/2026-1", "/api/meetings", "/api/councilors",
		"/api/issues", "/api/issues?status=approved", "/api/links?status=approved", "/api/coverage", "/api/config", "/documents", "/crawls"} {
		if w := get(t, h, "GET", p); w.Code != 200 {
			t.Errorf("GET %s signed out: %d", p, w.Code)
		}
	}
}

func TestShowPrivateOnlyForAdmin(t *testing.T) {
	st := testStore(t)
	h := New(st, Options{UI: testUI, Policy: privacy.ShowAll{}, AdminPassword: testHash()}).Handler()
	if body := get(t, h, "GET", "/api/documents/2026-1").Body.String(); strings.Contains(body, "Jane Private") {
		t.Error("--show-private reached a signed-out visitor")
	}
	c := signIn(t, h)
	if body := getWith(t, h, "/api/documents/2026-1", c).Body.String(); !strings.Contains(body, "Jane Private") {
		t.Error("--show-private hidden from the admin")
	}
}

func TestWaitText(t *testing.T) {
	for d, want := range map[string]string{"1s": "1 second", "300ms": "1 second", "59s": "59 seconds", "61s": "2 minutes", "15m0s": "15 minutes"} {
		dur, _ := time.ParseDuration(d)
		if got := waitText(dur); got != want {
			t.Errorf("waitText(%s) = %q, want %q", d, got, want)
		}
	}
}

// Suggestions are drafts for the admin to review; the public sees only
// what was approved.
func TestPublicSeesOnlyApproved(t *testing.T) {
	ctx := context.Background()
	st := testStore(t)
	var docID model.ID
	if err := st.DB().QueryRow(`SELECT id FROM document WHERE external_id = '2026-1'`).Scan(&docID); err != nil {
		t.Fatal(err)
	}
	if _, _, err := st.SyncIssueSuggestions(ctx, []store.IssueSuggestion{{Title: "Draft matter", Documents: []model.ID{docID}}}, nil); err != nil {
		t.Fatal(err)
	}
	h := New(st, Options{UI: testUI, AdminPassword: testHash()}).Handler()
	c := signIn(t, h)

	if body := get(t, h, "GET", "/api/issues").Body.String(); strings.Contains(body, "Draft matter") {
		t.Errorf("public issue list shows a suggestion: %s", body)
	}
	if w := get(t, h, "GET", "/api/issues/draft-matter"); w.Code != 404 {
		t.Errorf("public suggested issue: %d", w.Code)
	}
	if body := getWith(t, h, "/api/issues", c).Body.String(); !strings.Contains(body, "Draft matter") {
		t.Errorf("admin issue list misses the suggestion: %s", body)
	}
	if w := getWith(t, h, "/api/issues/draft-matter", c); w.Code != 200 {
		t.Errorf("admin suggested issue: %d", w.Code)
	}

	// An approved issue with a document only suggested for it: the public
	// sees neither the document nor its timeline entries.
	real, err := st.CreateIssue(ctx, "Real matter", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := st.SyncIssueSuggestions(ctx, nil, []store.MemberSuggestion{{IssueID: real, DocumentID: docID}}); err != nil {
		t.Fatal(err)
	}
	var is issueJSON
	json.Unmarshal(get(t, h, "GET", "/api/issues/real-matter").Body.Bytes(), &is)
	if is.Title != "Real matter" || len(is.Documents) != 0 || len(is.Timeline) != 0 {
		t.Errorf("public issue = %+v", is)
	}
	json.Unmarshal(getWith(t, h, "/api/issues/real-matter", c).Body.Bytes(), &is)
	if len(is.Documents) != 1 || is.Documents[0].Status != "suggested" || len(is.Timeline) == 0 {
		t.Errorf("admin issue = %+v", is)
	}
}
