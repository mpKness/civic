package store

import (
	"context"
	"database/sql"
	"fmt"
)

// Stats summarises what the database holds, for the status page. It holds
// counts only: no testimony names.
type Stats struct {
	// Counts are row counts of the main tables, keyed by a short name.
	Counts map[string]int
	// Pending are suggestions waiting for review, keyed by kind.
	Pending map[string]int
	// Testimony counts entries by submitter kind ("" is unknown).
	Testimony map[string]int
	// UnmatchedVoters are names in roll calls that matched no one in the
	// roster, with how many votes each cast, most first.
	UnmatchedVoters []NameCount
	// Raw describes the fetched bytes the raw store holds, by kind (pages,
	// files, other), counting identical fetches once.
	Raw map[string]BlobUsage
	// Database is SQLite's own accounting of the database file.
	Database DBUsage
	// Migration is the newest schema migration applied.
	Migration string
}

// NameCount is a name with a count.
type NameCount struct {
	Name  string
	Count int
}

// BlobUsage is a number of stored blobs and their total size.
type BlobUsage struct {
	Count int
	Bytes int64
}

// DBUsage is the database file's size and how much of it is free pages,
// which VACUUM would give back.
type DBUsage struct {
	Bytes     int64
	FreeBytes int64
}

// statTables are counted for Stats.Counts. The keys are what the API sends.
var statTables = []struct{ key, table string }{
	{"documents", "document"},
	{"meetings", "meeting"},
	{"agendaItems", "agenda_item"},
	{"rollCalls", "roll_call"},
	{"votes", "vote"},
	{"testimony", "testimony"},
	{"catalog", "document_catalog"},
	{"links", "document_link"},
	{"issues", "issue"},
	{"people", "person"},
	{"pages", "source_record"},
	{"crawls", "crawl_run"},
}

// maxUnmatched caps how many unmatched voter names Stats returns.
const maxUnmatched = 20

// Stats gathers the status page's numbers. Each is a cheap aggregate query.
func (s *Store) Stats(ctx context.Context) (Stats, error) {
	st := Stats{Counts: map[string]int{}, Pending: map[string]int{}, Testimony: map[string]int{}, Raw: map[string]BlobUsage{}}
	for _, t := range statTables {
		var n int
		if err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM `+t.table).Scan(&n); err != nil {
			return st, fmt.Errorf("count %s: %w", t.table, err)
		}
		st.Counts[t.key] = n
	}
	pending := []struct{ key, q string }{
		{"links", `SELECT count(*) FROM document_link WHERE status = 'suggested'`},
		{"issues", `SELECT count(*) FROM issue WHERE status = 'suggested'`},
		{"areas", `SELECT count(*) FROM document_area WHERE status = 'suggested'`},
		// Suggested additions to Issues already approved; a suggested Issue's
		// own documents are reviewed with it.
		{"issueDocuments", `SELECT count(*) FROM issue_document m JOIN issue i ON i.id = m.issue_id WHERE m.status = 'suggested' AND i.status = 'approved'`},
	}
	for _, p := range pending {
		var n int
		if err := s.db.QueryRowContext(ctx, p.q).Scan(&n); err != nil {
			return st, fmt.Errorf("pending %s: %w", p.key, err)
		}
		st.Pending[p.key] = n
	}
	err := s.each(ctx, `SELECT submitter_kind, count(*) FROM testimony GROUP BY submitter_kind`, nil, func(r *sql.Rows) error {
		var k string
		var n int
		if err := r.Scan(&k, &n); err != nil {
			return err
		}
		st.Testimony[k] = n
		return nil
	})
	if err != nil {
		return st, err
	}
	err = s.each(ctx, `
SELECT name_raw, count(*) FROM vote WHERE person_id IS NULL AND name_raw <> ''
GROUP BY name_raw ORDER BY count(*) DESC, name_raw LIMIT ?`, []any{maxUnmatched}, func(r *sql.Rows) error {
		var nc NameCount
		if err := r.Scan(&nc.Name, &nc.Count); err != nil {
			return err
		}
		st.UnmatchedVoters = append(st.UnmatchedVoters, nc)
		return nil
	})
	if err != nil {
		return st, err
	}
	err = s.each(ctx, `
SELECT kind, count(*), COALESCE(SUM(size), 0) FROM (
    SELECT MAX(size) AS size,
           CASE WHEN MAX(content_type) LIKE '%html%' THEN 'pages'
                WHEN MAX(content_type) LIKE '%pdf%' THEN 'files'
                ELSE 'other' END AS kind
    FROM source_record GROUP BY sha256)
GROUP BY kind`, nil, func(r *sql.Rows) error {
		var k string
		var u BlobUsage
		if err := r.Scan(&k, &u.Count, &u.Bytes); err != nil {
			return err
		}
		st.Raw[k] = u
		return nil
	})
	if err != nil {
		return st, err
	}
	var pageSize, pages, free int64
	if err := s.db.QueryRowContext(ctx, `PRAGMA page_size`).Scan(&pageSize); err != nil {
		return st, err
	}
	if err := s.db.QueryRowContext(ctx, `PRAGMA page_count`).Scan(&pages); err != nil {
		return st, err
	}
	if err := s.db.QueryRowContext(ctx, `PRAGMA freelist_count`).Scan(&free); err != nil {
		return st, err
	}
	st.Database = DBUsage{Bytes: pageSize * pages, FreeBytes: pageSize * free}
	err = s.db.QueryRowContext(ctx, `SELECT COALESCE(MAX(name), '') FROM schema_migration`).Scan(&st.Migration)
	return st, err
}

// Ping checks that the database answers a query.
func (s *Store) Ping(ctx context.Context) error {
	var one int
	return s.db.QueryRowContext(ctx, `SELECT 1`).Scan(&one)
}
