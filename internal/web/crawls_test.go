package web

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/mpKness/civic/internal/crawljob"
	"github.com/mpKness/civic/internal/ingest"
	"github.com/mpKness/civic/internal/source"
)

// stepCrawler publishes one page per tick on step, until the context ends.
type stepCrawler struct{ step chan struct{} }

func (c *stepCrawler) Crawl(ctx context.Context, q source.DiscoverQuery, opts ingest.CrawlOptions) (*ingest.CrawlStats, error) {
	st := &ingest.CrawlStats{}
	for {
		select {
		case <-ctx.Done():
			return st, ctx.Err()
		case _, ok := <-c.step:
			if !ok {
				return st, nil
			}
			st.Documents++
			opts.Progress(ingest.Progress{URL: "https://example.test/d", Kind: source.KindDocument, Result: "fetched", Counts: st.Counts()})
		}
	}
}

func post(t *testing.T, h http.Handler, path, body string, hdr map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest("POST", path, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	for k, v := range hdr {
		if k == "Host" {
			r.Host = v
			continue
		}
		r.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

var civic = map[string]string{"X-Civic": "1", "Host": "localhost:8080"}

func TestCrawlLifecycle(t *testing.T) {
	st := testStore(t)
	c := &stepCrawler{step: make(chan struct{})}
	m, err := crawljob.New(c, st)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	h := New(st, Options{UI: testUI, Crawls: m}).Handler()

	if body := get(t, h, "GET", "/api/config").Body.String(); !strings.Contains(body, `"readOnly":false`) {
		t.Errorf("config = %s", body)
	}
	for _, bad := range []string{`{}`, `{"since":"2026-13-01"}`, `{"since":"2026-11-01","until":"2026-10-01"}`, `{"since":"2026-11-01","bogus":1}`, `not json`} {
		if w := post(t, h, "/api/crawls", bad, civic); w.Code != 400 {
			t.Errorf("%s: %d %s", bad, w.Code, w.Body)
		}
	}
	w := post(t, h, "/api/crawls", `{"since":"2026-11-01","limit":3,"testimony":true}`, civic)
	if w.Code != 202 {
		t.Fatalf("start: %d %s", w.Code, w.Body)
	}
	var run crawlRunJSON
	json.Unmarshal(w.Body.Bytes(), &run)
	if run.ID == 0 || run.Status != "running" || run.Since != "2026-11-01" || !run.Testimony {
		t.Errorf("run = %+v", run)
	}
	if w := post(t, h, "/api/crawls", `{"since":"2026-11-01"}`, civic); w.Code != 409 {
		t.Errorf("second start: %d", w.Code)
	}

	// Stream progress over a real connection.
	srv := httptest.NewServer(h)
	defer srv.Close()
	resp, err := http.Get(srv.URL + "/api/crawls/1/events")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if ct := resp.Header.Get("Content-Type"); ct != "text/event-stream" {
		t.Fatalf("content type %q", ct)
	}
	sc := bufio.NewScanner(resp.Body)
	next := func() string {
		for sc.Scan() {
			if strings.HasPrefix(sc.Text(), "event: ") {
				ev := strings.TrimPrefix(sc.Text(), "event: ")
				sc.Scan()
				return ev + " " + strings.TrimPrefix(sc.Text(), "data: ")
			}
		}
		return ""
	}
	c.step <- struct{}{}
	if e := next(); !strings.HasPrefix(e, "page ") || !strings.Contains(e, `"documents":1`) {
		t.Errorf("first event = %q", e)
	}

	var list crawlListJSON
	json.Unmarshal(get(t, h, "GET", "/api/crawls").Body.Bytes(), &list)
	if list.Active == nil || list.Active.Counts.Documents != 1 || len(list.Runs) != 1 || list.Runs[0].Counts.Documents != 1 {
		t.Errorf("list while running = %+v", list)
	}

	if w := post(t, h, "/api/crawls/99/cancel", "", civic); w.Code != 409 {
		t.Errorf("cancel unknown: %d", w.Code)
	}
	if w := post(t, h, "/api/crawls/1/cancel", "", civic); w.Code != 202 {
		t.Errorf("cancel: %d %s", w.Code, w.Body)
	}
	if e := next(); !strings.HasPrefix(e, "done ") {
		t.Errorf("after cancel = %q", e)
	}
	m.Wait()

	var got crawlRunJSON
	json.Unmarshal(get(t, h, "GET", "/api/crawls/1").Body.Bytes(), &got)
	if got.Status != "cancelled" || got.Counts.Documents != 1 || got.FinishedAt == "" {
		t.Errorf("finished run = %+v", got)
	}
	// A finished run's stream is a single done event.
	if body := get(t, h, "GET", "/api/crawls/1/events").Body.String(); !strings.HasPrefix(body, "event: done\n") {
		t.Errorf("finished stream = %q", body)
	}
	for _, p := range []string{"/api/crawls/2", "/api/crawls/x", "/api/crawls/2/events"} {
		if w := get(t, h, "GET", p); w.Code != 404 {
			t.Errorf("GET %s: %d", p, w.Code)
		}
	}
}

func TestWriteGuard(t *testing.T) {
	st := testStore(t)
	m, _ := crawljob.New(&stepCrawler{step: make(chan struct{})}, st)
	defer m.Close()
	h := New(st, Options{UI: testUI, Crawls: m, AllowedHosts: []string{"civic.example.org"}}).Handler()
	const body = `{"since":"2026-13-01"}` // invalid on purpose: getting past the guard yields 400
	cases := []struct {
		name string
		hdr  map[string]string
		code int
	}{
		{"no header", map[string]string{}, 403},
		{"cross-origin", map[string]string{"X-Civic": "1", "Origin": "https://evil.test"}, 403},
		{"cross-site fetch", map[string]string{"X-Civic": "1", "Sec-Fetch-Site": "cross-site"}, 403},
		{"rebound host", map[string]string{"X-Civic": "1", "Host": "evil.test:8080"}, 403},
		{"same origin", map[string]string{"X-Civic": "1", "Origin": "http://example.com", "Sec-Fetch-Site": "same-origin", "Host": "example.com"}, 403}, // host not allowed
		{"localhost", map[string]string{"X-Civic": "1", "Host": "localhost:8080", "Origin": "http://localhost:8080"}, 400},
		{"ipv4 loopback", map[string]string{"X-Civic": "1", "Host": "127.0.0.1:8080"}, 400},
		{"ipv6 loopback", map[string]string{"X-Civic": "1", "Host": "[::1]:8080"}, 400},
		{"allowed host", map[string]string{"X-Civic": "1", "Host": "civic.example.org", "Origin": "https://civic.example.org"}, 400},
	}
	for _, c := range cases {
		if w := post(t, h, "/api/crawls", body, c.hdr); w.Code != c.code {
			t.Errorf("%s: %d %s", c.name, w.Code, w.Body)
		}
	}
}

func TestReadOnly(t *testing.T) {
	h := New(testStore(t), Options{UI: testUI}).Handler()
	if body := get(t, h, "GET", "/api/config").Body.String(); !strings.Contains(body, `"readOnly":true`) {
		t.Errorf("config = %s", body)
	}
	if w := post(t, h, "/api/crawls", `{"since":"2026-11-01"}`, civic); w.Code != 403 {
		t.Errorf("start on read-only server: %d", w.Code)
	}
	if body := get(t, h, "GET", "/api/crawls").Body.String(); !strings.Contains(body, `"active":null`) || !strings.Contains(body, `"runs":[]`) {
		t.Errorf("list = %s", body)
	}
}
