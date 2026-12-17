package web

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mpKness/civic/internal/ingest"
)

func TestStatusAPI(t *testing.T) {
	st := testStore(t)
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "raw", "ab", "cd"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "raw", "ab", "cd", "abcd1"), []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	h := newAdmin(t, st, Options{UI: testUI, DataDir: dir, Build: BuildInfo{Version: "v-test", GoVersion: "go-test"}})
	w := get(t, h, "GET", "/api/status")
	if w.Code != 200 {
		t.Fatalf("status %d: %s", w.Code, w.Body)
	}
	body := w.Body.String()
	for _, name := range []string{"Jane Private", "Sam Quiet", "Jo Member"} {
		if strings.Contains(body, name) {
			t.Errorf("status leaks testimony name %q", name)
		}
	}
	var s statusJSON
	if err := json.Unmarshal(w.Body.Bytes(), &s); err != nil {
		t.Fatal(err)
	}
	if s.Build.Version != "v-test" || s.StartedAt == "" || !s.ReadOnly || s.Migration == "" {
		t.Errorf("build/server = %+v %q %v %q", s.Build, s.StartedAt, s.ReadOnly, s.Migration)
	}
	if s.Counts["documents"] != 1 || s.Testimony["unknown"] != 2 || s.Testimony["organization"] != 1 {
		t.Errorf("counts = %v, testimony = %v", s.Counts, s.Testimony)
	}
	if len(s.UnmatchedVoters) != 1 || s.UnmatchedVoters[0].Name != "Smith" {
		t.Errorf("unmatched = %v", s.UnmatchedVoters)
	}
	if s.Storage.Raw == nil || s.Storage.Raw.Count != 1 || s.Storage.Raw.Bytes != 5 || s.Storage.DataDir != dir {
		t.Errorf("storage = %+v", s.Storage)
	}
	if s.Status != "attention" || len(s.Attention) == 0 || s.Attention[0].Level != "warn" ||
		!strings.Contains(s.Attention[0].Message, "matched no one") {
		t.Errorf("attention = %s %+v", s.Status, s.Attention)
	}
	if s.Crawl.Last != nil || s.Crawl.Gaps == nil {
		t.Errorf("crawl = %+v", s.Crawl)
	}
}

func TestAttention(t *testing.T) {
	now := time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC)
	messages := func(a []attentionJSON) string {
		var b strings.Builder
		for _, x := range a {
			b.WriteString(x.Level + ": " + x.Message + "\n")
		}
		return b.String()
	}

	ok := &statusJSON{Pending: map[string]int{}}
	ok.Crawl.Last = &crawlRunJSON{Status: "succeeded"}
	if got := attention(ok, now.Add(-24*time.Hour), now); len(got) != 0 {
		t.Errorf("healthy: %s", messages(got))
	}

	partial := &statusJSON{Pending: map[string]int{}}
	partial.Crawl.Last = &crawlRunJSON{Status: "with_errors", Counts: ingest.CrawlCounts{Errors: 2}}
	if got := messages(attention(partial, now.Add(-24*time.Hour), now)); got != "warn: The last crawl had 2 page errors.\n" {
		t.Errorf("with errors: %q", got)
	}

	bad := &statusJSON{Pending: map[string]int{"links": 3, "issues": 1}}
	bad.Crawl.Last = &crawlRunJSON{Status: "failed", Error: "portland.gov returned 503"}
	bad.Crawl.Gaps = []rangeJSON{{From: "2026-01-01", To: "2026-02-01"}}
	bad.Storage = storageJSON{DatabaseBytes: 40 << 20, DatabaseFreeBytes: 20 << 20,
		Disk: &diskJSON{TotalBytes: 100, FreeBytes: 5}}
	got := messages(attention(bad, now.Add(-10*24*time.Hour), now))
	for _, want := range []string{
		"warn: The last crawl failed: portland.gov returned 503.",
		"warn: No successful crawl in 10 days.",
		"warn: The data volume is 95% full.",
		"info: 1 gap between crawled date ranges.",
		"info: 3 suggested document links waiting for review.",
		"info: 1 suggested Issue waiting for review.",
		"info: About 20 MB of the database is unused space",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	if strings.Index(got, "info:") < strings.LastIndex(got, "warn:") {
		t.Errorf("warnings should come first:\n%s", got)
	}

	// A running crawl is not stale.
	running := &statusJSON{Pending: map[string]int{}}
	running.Crawl.Active = &crawlRunJSON{Status: "running"}
	if got := attention(running, time.Time{}, now); len(got) != 0 {
		t.Errorf("running: %s", messages(got))
	}
}

func TestHealthz(t *testing.T) {
	st := testStore(t)
	h := New(st, Options{UI: testUI}).Handler()
	if w := get(t, h, "GET", "/healthz"); w.Code != 200 || w.Body.String() != "ok\n" {
		t.Errorf("healthy: %d %q", w.Code, w.Body)
	}
	st.Close()
	if w := get(t, h, "GET", "/healthz"); w.Code != 503 {
		t.Errorf("closed database: %d %q", w.Code, w.Body)
	}
}
