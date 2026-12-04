package fetch

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/mpKness/civic/internal/rawstore"
	"github.com/mpKness/civic/internal/store"
)

type fakeClock struct {
	mu    sync.Mutex
	t     time.Time
	slept []time.Duration
}

func (f *fakeClock) Now() time.Time { f.mu.Lock(); defer f.mu.Unlock(); return f.t }
func (f *fakeClock) Sleep(_ context.Context, d time.Duration) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.slept = append(f.slept, d)
	if d > 0 {
		f.t = f.t.Add(d)
	}
	return nil
}
func (f *fakeClock) Advance(d time.Duration) { f.mu.Lock(); f.t = f.t.Add(d); f.mu.Unlock() }

type server struct {
	*httptest.Server
	mu       sync.Mutex
	hits     map[string]int
	agents   []string
	robots   string
	robotsSt int
}

func newServer(t *testing.T) *server {
	s := &server{hits: map[string]int{}, robots: "User-agent: *\nDisallow: /private/\n", robotsSt: 200}
	mux := http.NewServeMux()
	mux.HandleFunc("/robots.txt", func(w http.ResponseWriter, r *http.Request) {
		s.record(r)
		w.WriteHeader(s.robotsSt)
		w.Write([]byte(s.robots))
	})
	mux.HandleFunc("/doc", func(w http.ResponseWriter, r *http.Request) {
		s.record(r)
		if r.Header.Get("If-None-Match") == `"v1"` {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("ETag", `"v1"`)
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte("<html>doc</html>"))
	})
	mux.HandleFunc("/old", func(w http.ResponseWriter, r *http.Request) {
		s.record(r)
		http.Redirect(w, r, "/doc", http.StatusMovedPermanently)
	})
	mux.HandleFunc("/flaky", func(w http.ResponseWriter, r *http.Request) {
		s.record(r)
		if s.count("/flaky") == 1 {
			w.Header().Set("Retry-After", "7")
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		if s.count("/flaky") == 2 {
			// Drop the connection mid-response.
			hj, _ := w.(http.Hijacker)
			conn, _, _ := hj.Hijack()
			conn.Write([]byte("HTTP/1.1 200 OK\r\nContent-Length: 100\r\n\r\npartial"))
			conn.Close()
			return
		}
		w.Write([]byte("ok"))
	})
	mux.HandleFunc("/down", func(w http.ResponseWriter, r *http.Request) {
		s.record(r)
		w.WriteHeader(http.StatusServiceUnavailable)
	})
	mux.HandleFunc("/missing", func(w http.ResponseWriter, r *http.Request) {
		s.record(r)
		http.NotFound(w, r)
	})
	mux.HandleFunc("/private/x", func(w http.ResponseWriter, r *http.Request) {
		s.record(r)
		w.Write([]byte("secret"))
	})
	s.Server = httptest.NewServer(mux)
	t.Cleanup(s.Close)
	return s
}

func (s *server) record(r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.hits[r.URL.Path]++
	s.agents = append(s.agents, r.UserAgent())
}

func (s *server) count(path string) int { s.mu.Lock(); defer s.mu.Unlock(); return s.hits[path] }

func newClient(t *testing.T) (*Client, *fakeClock, *store.Store) {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "c.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	raw, err := rawstore.New(filepath.Join(dir, "raw"))
	if err != nil {
		t.Fatal(err)
	}
	clk := &fakeClock{t: time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)}
	c := New(st, raw, Options{UserAgent: "civic-test/1.0 (+https://example.test)", MinInterval: 2 * time.Second,
		Jitter: time.Nanosecond, Now: clk.Now, Sleep: clk.Sleep})
	return c, clk, st
}

func TestGetStoresRecordAndUsesCache(t *testing.T) {
	srv := newServer(t)
	c, clk, _ := newClient(t)
	ctx := context.Background()

	res, err := c.Get(ctx, Request{URL: srv.URL + "/doc#frag", AdapterID: "a", PageKind: "document"})
	if err != nil {
		t.Fatal(err)
	}
	if string(res.Body) != "<html>doc</html>" || res.FromCache || res.Record.ID == 0 || res.Record.SHA256 != rawstore.Sum(res.Body) {
		t.Fatalf("result = %+v", res.Record)
	}
	if res.Record.URL != srv.URL+"/doc" {
		t.Errorf("fragment not stripped: %s", res.Record.URL)
	}
	for _, ua := range srv.agents {
		if ua != "civic-test/1.0 (+https://example.test)" {
			t.Errorf("User-Agent = %q", ua)
		}
	}

	// Within TTL: no request at all.
	clk.Advance(time.Hour)
	res2, err := c.Get(ctx, Request{URL: srv.URL + "/doc"})
	if err != nil || !res2.FromCache || srv.count("/doc") != 1 {
		t.Fatalf("expected cache hit: %+v %v hits=%d", res2, err, srv.count("/doc"))
	}

	// Past TTL: conditional GET, server says 304, body comes from the store.
	clk.Advance(48 * time.Hour)
	res3, err := c.Get(ctx, Request{URL: srv.URL + "/doc"})
	if err != nil {
		t.Fatal(err)
	}
	if res3.FromCache || res3.Record.HTTPStatus != 304 || string(res3.Body) != "<html>doc</html>" || srv.count("/doc") != 2 {
		t.Fatalf("expected 304 revalidation: %+v hits=%d", res3.Record, srv.count("/doc"))
	}
	// robots.txt is cached for 24h, so it was fetched once at the start and
	// once more after the 48h jump.
	if srv.count("/robots.txt") != 2 {
		t.Errorf("robots fetched %d times, want 2", srv.count("/robots.txt"))
	}
}

func TestRateLimit(t *testing.T) {
	srv := newServer(t)
	c, clk, _ := newClient(t)
	ctx := context.Background()
	for i := 0; i < 3; i++ {
		if _, err := c.Get(ctx, Request{URL: srv.URL + "/doc", Refresh: true}); err != nil {
			t.Fatal(err)
		}
	}
	// robots + 3 requests: every request after the first waited ~MinInterval.
	var waits int
	for _, d := range clk.slept {
		if d >= 2*time.Second-time.Millisecond {
			waits++
		}
	}
	if waits != 3 {
		t.Errorf("slept %v; want 3 waits of ~2s", clk.slept)
	}
}

func TestRobotsDisallow(t *testing.T) {
	srv := newServer(t)
	c, _, _ := newClient(t)
	_, err := c.Get(context.Background(), Request{URL: srv.URL + "/private/x"})
	if !errors.Is(err, ErrDisallowed) {
		t.Fatalf("err = %v, want ErrDisallowed", err)
	}
	if srv.count("/private/x") != 0 {
		t.Error("disallowed URL was requested")
	}
}

func TestRobotsServerErrorDisallowsAll(t *testing.T) {
	srv := newServer(t)
	srv.robotsSt = 503
	c, _, _ := newClient(t)
	if _, err := c.Get(context.Background(), Request{URL: srv.URL + "/doc"}); !errors.Is(err, ErrDisallowed) {
		t.Fatalf("err = %v, want ErrDisallowed", err)
	}
}

func TestRobots404AllowsAll(t *testing.T) {
	srv := newServer(t)
	srv.robotsSt = 404
	c, _, _ := newClient(t)
	if _, err := c.Get(context.Background(), Request{URL: srv.URL + "/private/x"}); err != nil {
		t.Fatal(err)
	}
}

func TestRedirectAndErrors(t *testing.T) {
	srv := newServer(t)
	c, _, st := newClient(t)
	ctx := context.Background()
	res, err := c.Get(ctx, Request{URL: srv.URL + "/old"})
	if err != nil {
		t.Fatal(err)
	}
	if res.Record.FinalURL != srv.URL+"/doc" {
		t.Errorf("final url = %s", res.Record.FinalURL)
	}
	// The cache can be found by the final URL too.
	if _, err := st.LatestSourceRecord(ctx, srv.URL+"/doc"); err != nil {
		t.Error(err)
	}

	_, err = c.Get(ctx, Request{URL: srv.URL + "/missing"})
	var he *HTTPError
	if !errors.As(err, &he) || he.Status != 404 || he.Record.ID == 0 {
		t.Fatalf("err = %v", err)
	}
	if _, err := c.Cached(ctx, srv.URL+"/missing"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("failed fetch should not be served from cache: %v", err)
	}
}

func TestAgentToken(t *testing.T) {
	if got := agentToken("civic/0.1 (+https://x)"); got != "civic" {
		t.Errorf("got %q", got)
	}
}

func TestRetries(t *testing.T) {
	srv := newServer(t)
	c, clk, _ := newClient(t)
	ctx := context.Background()
	res, err := c.Get(ctx, Request{URL: srv.URL + "/flaky"})
	if err != nil {
		t.Fatal(err)
	}
	if string(res.Body) != "ok" || srv.count("/flaky") != 3 {
		t.Fatalf("body %q after %d attempts", res.Body, srv.count("/flaky"))
	}
	var sawRetryAfter, sawBackoff bool
	for _, d := range clk.slept {
		sawRetryAfter = sawRetryAfter || d == 7*time.Second
		sawBackoff = sawBackoff || d == 10*time.Second // second retry: 2 x 5s
	}
	if !sawRetryAfter || !sawBackoff {
		t.Errorf("sleeps = %v", clk.slept)
	}

	// Persistent 503: gives up after 3 attempts and records the response.
	_, err = c.Get(ctx, Request{URL: srv.URL + "/down"})
	var he *HTTPError
	if !errors.As(err, &he) || he.Status != 503 || srv.count("/down") != 3 {
		t.Errorf("err = %v, attempts %d", err, srv.count("/down"))
	}
}
