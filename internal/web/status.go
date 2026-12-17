package web

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"sort"
	"sync"
	"time"

	"github.com/mpKness/civic/internal/store"
)

// BuildInfo says which build of civic is running.
type BuildInfo struct {
	Version   string `json:"version,omitempty"`  // set at link time, e.g. by the Dockerfile
	Commit    string `json:"commit,omitempty"`   // git commit, when Go recorded one
	Time      string `json:"time,omitempty"`     // commit time
	Modified  bool   `json:"modified,omitempty"` // built from a tree with uncommitted changes
	GoVersion string `json:"goVersion"`
}

// ReadBuildInfo combines a link-time version with what the Go toolchain
// recorded in the binary.
func ReadBuildInfo(version string) BuildInfo {
	b := BuildInfo{Version: version, GoVersion: runtime.Version()}
	if bi, ok := debug.ReadBuildInfo(); ok {
		for _, s := range bi.Settings {
			switch s.Key {
			case "vcs.revision":
				b.Commit = s.Value
			case "vcs.time":
				b.Time = s.Value
			case "vcs.modified":
				b.Modified = s.Value == "true"
			}
		}
	}
	return b
}

// Thresholds for the status page's warnings.
const (
	staleAfter     = 8 * 24 * time.Hour // a weekly crawl that missed a run
	lowDiskPercent = 10
	vacuumMinBytes = 10 << 20
	diskCacheFor   = time.Minute
)

type attentionJSON struct {
	Level   string `json:"level"` // warn or info
	Message string `json:"message"`
	Link    string `json:"link,omitempty"`
}

type diskJSON struct {
	Path       string `json:"path"`
	TotalBytes uint64 `json:"totalBytes"`
	FreeBytes  uint64 `json:"freeBytes"`
}

type blobJSON struct {
	Count int   `json:"count"`
	Bytes int64 `json:"bytes"`
}

type storageJSON struct {
	DataDir string `json:"dataDir,omitempty"`
	// Database is the SQLite file plus its write-ahead log, as on disk.
	DatabaseBytes int64 `json:"databaseBytes"`
	// DatabaseFreeBytes is space inside the file that VACUUM would give back.
	DatabaseFreeBytes int64 `json:"databaseFreeBytes"`
	// Raw is the raw page store as found on disk (counted at most once a minute).
	Raw *blobJSON `json:"raw,omitempty"`
	// RawByKind is what the database says the raw store holds.
	RawByKind map[string]blobJSON `json:"rawByKind"`
	Disk      *diskJSON           `json:"disk,omitempty"`
	CheckedAt string              `json:"checkedAt,omitempty"`
}

type statusJSON struct {
	Status    string          `json:"status"` // ok, or attention when any warning is listed
	Attention []attentionJSON `json:"attention"`
	Build     BuildInfo       `json:"build"`
	StartedAt string          `json:"startedAt"`
	Now       string          `json:"now"`
	ReadOnly  bool            `json:"readOnly"`
	Migration string          `json:"migration"`

	Crawl struct {
		Active        *crawlRunJSON `json:"active"`
		Last          *crawlRunJSON `json:"last"`
		LastSucceeded *crawlRunJSON `json:"lastSucceeded"`
		Gaps          []rangeJSON   `json:"gaps"`
		Complete      []rangeJSON   `json:"complete"`
	} `json:"crawl"`

	Counts          map[string]int `json:"counts"`
	Pending         map[string]int `json:"pending"`
	Testimony       map[string]int `json:"testimony"` // by submitter kind; "unknown" for none
	UnmatchedVoters []nameCount    `json:"unmatchedVoters"`
	Storage         storageJSON    `json:"storage"`
}

type nameCount struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

// diskCache keeps the raw store walk and free-space check from running on
// every page load: the raw store can hold many thousands of files.
type diskCache struct {
	mu   sync.Mutex
	at   time.Time
	raw  *blobJSON
	disk *diskJSON
}

func (s *Server) diskUsage() (*blobJSON, *diskJSON, time.Time) {
	s.disk.mu.Lock()
	defer s.disk.mu.Unlock()
	if !s.disk.at.IsZero() && time.Since(s.disk.at) < diskCacheFor {
		return s.disk.raw, s.disk.disk, s.disk.at
	}
	s.disk.raw, s.disk.disk = nil, nil
	if s.dataDir != "" {
		if raw, err := walkSize(filepath.Join(s.dataDir, "raw")); err == nil {
			s.disk.raw = raw
		} else {
			s.log.Warn("status: measure raw store", "err", err)
		}
		if total, free, ok := diskSpace(s.dataDir); ok {
			s.disk.disk = &diskJSON{Path: s.dataDir, TotalBytes: total, FreeBytes: free}
		}
	}
	s.disk.at = time.Now()
	return s.disk.raw, s.disk.disk, s.disk.at
}

func walkSize(dir string) (*blobJSON, error) {
	out := &blobJSON{}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Type().IsRegular() {
			info, err := d.Info()
			if err != nil {
				return err
			}
			out.Count++
			out.Bytes += info.Size()
		}
		return nil
	})
	if errors.Is(err, fs.ErrNotExist) {
		return &blobJSON{}, nil
	}
	return out, err
}

func fileSize(p string) int64 {
	if info, err := os.Stat(p); err == nil {
		return info.Size()
	}
	return 0
}

func (s *Server) status(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	stats, err := s.store.Stats(ctx)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	cov, err := s.store.Coverage(ctx, store.CoverageFilter{})
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	runs, err := s.store.CrawlRuns(ctx, 20)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	now := time.Now()
	out := statusJSON{
		Attention: []attentionJSON{}, Build: s.build, StartedAt: stamp(s.started), Now: stamp(now),
		ReadOnly: s.readOnly(), Migration: stats.Migration,
		Counts: stats.Counts, Pending: stats.Pending, Testimony: map[string]int{}, UnmatchedVoters: []nameCount{},
	}
	for k, n := range stats.Testimony {
		if k == "" {
			k = "unknown"
		}
		out.Testimony[k] += n
	}
	for _, v := range stats.UnmatchedVoters {
		out.UnmatchedVoters = append(out.UnmatchedVoters, nameCount{v.Name, v.Count})
	}
	out.Crawl.Gaps, out.Crawl.Complete = ranges(cov.Gaps), ranges(cov.Complete)
	if s.crawls != nil {
		if st, ok := s.crawls.Active(); ok {
			a := activeJSON(st)
			out.Crawl.Active = &a
		}
	}
	for _, run := range runs {
		if run.Status == store.CrawlRunning {
			continue
		}
		if out.Crawl.Last == nil {
			j := runJSON(run)
			out.Crawl.Last = &j
		}
		if run.Status == store.CrawlSucceeded {
			j := runJSON(run)
			out.Crawl.LastSucceeded = &j
			break
		}
	}

	out.Storage = storageJSON{DataDir: s.dataDir, DatabaseFreeBytes: stats.Database.FreeBytes, RawByKind: map[string]blobJSON{}}
	if s.dbPath != "" {
		out.Storage.DatabaseBytes = fileSize(s.dbPath) + fileSize(s.dbPath+"-wal")
	} else {
		out.Storage.DatabaseBytes = stats.Database.Bytes
	}
	for k, u := range stats.Raw {
		out.Storage.RawByKind[k] = blobJSON{u.Count, u.Bytes}
	}
	raw, disk, checked := s.diskUsage()
	out.Storage.Raw, out.Storage.Disk = raw, disk
	if s.dataDir != "" {
		out.Storage.CheckedAt = stamp(checked)
	}

	lastOK := cov.LastCrawled // older than the runs read above, if none of them succeeded
	if out.Crawl.LastSucceeded != nil {
		lastOK, _ = time.Parse(time.RFC3339, out.Crawl.LastSucceeded.FinishedAt)
	}
	out.Attention = attention(&out, lastOK, now)
	out.Status = "ok"
	for _, a := range out.Attention {
		if a.Level == "warn" {
			out.Status = "attention"
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// attention lists what an operator should look at, warnings first.
func attention(st *statusJSON, lastCrawled, now time.Time) []attentionJSON {
	var out []attentionJSON
	add := func(level, link, format string, args ...any) {
		out = append(out, attentionJSON{Level: level, Message: fmt.Sprintf(format, args...), Link: link})
	}
	if last := st.Crawl.Last; last != nil && last.Status != store.CrawlSucceeded {
		msg := fmt.Sprintf("The last crawl %s", last.Status)
		if last.Error != "" {
			msg += ": " + last.Error
		}
		add("warn", "/crawls", "%s.", msg)
	} else if last != nil && last.Counts.Errors > 0 {
		add("warn", "/crawls", "The last crawl had %s.", plural(last.Counts.Errors, "page error", "page errors"))
	}
	switch {
	case st.Crawl.Active != nil:
	case lastCrawled.IsZero():
		add("info", "/crawls", "No crawl has finished successfully yet.")
	case now.Sub(lastCrawled) > staleAfter:
		add("warn", "/crawls", "No successful crawl in %d days.", int(now.Sub(lastCrawled).Hours()/24))
	}
	if n := len(st.UnmatchedVoters); n > 0 {
		add("warn", "", "%s in roll calls matched no one in the roster.", plural(n, "voter name", "voter names"))
	}
	if d := st.Storage.Disk; d != nil && d.TotalBytes > 0 && d.FreeBytes*100 < d.TotalBytes*lowDiskPercent {
		add("warn", "", "The data volume is %d%% full.", 100-int(d.FreeBytes*100/d.TotalBytes))
	}
	if n := len(st.Crawl.Gaps); n > 0 {
		add("info", "/crawls", "%s between crawled date ranges.", plural(n, "gap", "gaps"))
	}
	if n := st.Pending["links"]; n > 0 {
		add("info", "/review?tab=links", "%s waiting for review.", plural(n, "suggested document link", "suggested document links"))
	}
	if n := st.Pending["issues"]; n > 0 {
		add("info", "/review", "%s waiting for review.", plural(n, "suggested Issue", "suggested Issues"))
	}
	if n := st.Pending["issueDocuments"]; n > 0 {
		add("info", "/review", "%s to existing Issues waiting for review.", plural(n, "suggested document", "suggested documents"))
	}
	if n := st.Pending["areas"]; n > 0 {
		add("info", "/review?tab=places", "%s waiting for review.", plural(n, "suggested place", "suggested places"))
	}
	if f := st.Storage.DatabaseFreeBytes; f >= vacuumMinBytes && f*4 >= st.Storage.DatabaseBytes {
		add("info", "", "About %d MB of the database is unused space that VACUUM would give back.", f>>20)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Level == "warn" && out[j].Level != "warn" })
	if out == nil {
		out = []attentionJSON{}
	}
	return out
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

// healthz answers the container host's health checks: 200 when the
// database answers, 503 when it doesn't.
func (s *Server) healthz(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if err := s.store.Ping(ctx); err != nil {
		s.log.Error("health check failed", "err", err)
		w.WriteHeader(http.StatusServiceUnavailable)
		w.Write([]byte("database unavailable\n"))
		return
	}
	w.Write([]byte("ok\n"))
}
