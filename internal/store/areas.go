package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/mpKness/civic/internal/model"
)

// Areas of the city a document is about. The system suggests them from the
// places a document names; a person approves or rejects each one, as with
// links. Only approved areas are public.

// Area layers that are not boundary layers.
const (
	AreaNamed    = "area"     // a named part of the city, e.g. "Central Eastside"
	AreaCitywide = "citywide" // applies to the whole city
)

// DocumentArea is one document-to-area link.
type DocumentArea struct {
	ID         model.ID
	DocumentID model.ID
	Layer      string // council_district, neighborhood, area, citywide
	Name       string // "3", "Cully", "Central Eastside", "Citywide"
	Status     string // suggested, approved, rejected
	Origin     string // address, neighborhood, district, area, citywide, manual
	Evidence   string
	Score      float64
	CreatedAt  time.Time
	DecidedAt  time.Time
	DecidedBy  string
}

// DocumentAreaView adds the document's number and title.
type DocumentAreaView struct {
	DocumentArea
	Number  string
	Title   string
	DocType string
}

// PlaceInput is one place with its document, for building suggestions.
type PlaceInput struct {
	DocumentID model.ID
	model.Place
}

// AllPlaces returns every stored place, by document.
func (s *Store) AllPlaces(ctx context.Context) ([]PlaceInput, error) {
	var out []PlaceInput
	err := s.each(ctx, `SELECT document_id, kind, value, text, context, in_title, source_record_id FROM document_place ORDER BY document_id, id`, nil, func(r *sql.Rows) error {
		var p PlaceInput
		var inTitle int
		if err := r.Scan(&p.DocumentID, &p.Kind, &p.Value, &p.Text, &p.Context, &inTitle, &p.SourceRecordID); err != nil {
			return err
		}
		p.Place.DocumentID, p.InTitle = p.DocumentID, inTitle == 1
		out = append(out, p)
		return nil
	})
	return out, err
}

// Geocode is a cached address lookup.
type Geocode struct {
	Query   string
	Matched bool
	Lon     float64
	Lat     float64
	Address string // as the geocoder matched it
	Source  string
}

// CachedGeocode returns an earlier lookup of query, if any.
func (s *Store) CachedGeocode(ctx context.Context, query string) (*Geocode, error) {
	g := Geocode{Query: query}
	var status string
	err := s.db.QueryRowContext(ctx, `SELECT status, lon, lat, matched, source FROM geocode WHERE query = ?`, query).
		Scan(&status, &g.Lon, &g.Lat, &g.Address, &g.Source)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	g.Matched = status == "matched"
	return &g, nil
}

// SaveGeocode records a lookup's result, matched or not.
func (s *Store) SaveGeocode(ctx context.Context, g Geocode) error {
	status := "nomatch"
	if g.Matched {
		status = "matched"
	}
	_, err := s.db.ExecContext(ctx, `
INSERT INTO geocode(query, status, lon, lat, matched, source, fetched_at) VALUES (?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (query) DO UPDATE SET status = excluded.status, lon = excluded.lon, lat = excluded.lat,
    matched = excluded.matched, source = excluded.source, fetched_at = excluded.fetched_at`,
		g.Query, status, g.Lon, g.Lat, g.Address, g.Source, now())
	return err
}

// SyncAreaSuggestions records a full set of suggestions from one run, the
// same way as SyncSuggestions does for links: new ones are added, ones still
// suggested get fresh evidence, decided ones are left alone, and earlier
// suggestions no longer made are removed.
func (s *Store) SyncAreaSuggestions(ctx context.Context, areas []DocumentArea) (added, removed int, err error) {
	err = s.tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `CREATE TEMP TABLE IF NOT EXISTS area_seen (id INTEGER PRIMARY KEY)`); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM area_seen`); err != nil {
			return err
		}
		ts := now()
		for _, a := range areas {
			var id model.ID
			err := tx.QueryRowContext(ctx, `SELECT id FROM document_area WHERE document_id = ? AND layer = ? AND name = ?`, a.DocumentID, a.Layer, a.Name).Scan(&id)
			inserted := errors.Is(err, sql.ErrNoRows)
			if err != nil && !inserted {
				return err
			}
			if err := tx.QueryRowContext(ctx, `
INSERT INTO document_area (document_id, layer, name, status, origin, evidence, score, created_at)
VALUES (?, ?, ?, 'suggested', ?, ?, ?, ?)
ON CONFLICT (document_id, layer, name) DO UPDATE SET
    origin = CASE WHEN status = 'suggested' THEN excluded.origin ELSE origin END,
    evidence = CASE WHEN status = 'suggested' THEN excluded.evidence ELSE evidence END,
    score = excluded.score
RETURNING id`, a.DocumentID, a.Layer, a.Name, a.Origin, a.Evidence, a.Score, ts).Scan(&id); err != nil {
				return fmt.Errorf("suggest area: %w", err)
			}
			if inserted {
				added++
			}
			if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO area_seen(id) VALUES (?)`, id); err != nil {
				return err
			}
		}
		res, err := tx.ExecContext(ctx, `DELETE FROM document_area WHERE status = 'suggested' AND origin <> 'manual' AND id NOT IN (SELECT id FROM area_seen)`)
		if err != nil {
			return err
		}
		n, _ := res.RowsAffected()
		removed = int(n)
		return nil
	})
	return added, removed, err
}

// DecideArea approves, rejects or (with "suggested") undoes a decision.
func (s *Store) DecideArea(ctx context.Context, id model.ID, status, by string) error {
	switch status {
	case LinkApproved, LinkRejected, LinkSuggested:
	default:
		return ErrBadLink
	}
	decided := now()
	if status == LinkSuggested {
		decided, by = "", ""
	}
	res, err := s.db.ExecContext(ctx, `UPDATE document_area SET status = ?, decided_at = ?, decided_by = ? WHERE id = ?`, status, decided, by, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// AreaFilter selects document areas.
type AreaFilter struct {
	ID       model.ID
	Status   string // "" for all
	Document model.ID
	Limit    int
	Offset   int
}

// DocumentAreas lists document areas, best suggestions first.
func (s *Store) DocumentAreas(ctx context.Context, f AreaFilter) ([]DocumentAreaView, error) {
	where, args := "1 = 1", []any{}
	if f.ID != 0 {
		where += " AND a.id = ?"
		args = append(args, f.ID)
	}
	if f.Status != "" {
		where += " AND a.status = ?"
		args = append(args, f.Status)
	}
	if f.Document != 0 {
		where += " AND a.document_id = ?"
		args = append(args, f.Document)
	}
	limit := f.Limit
	if limit <= 0 {
		limit = -1
	}
	args = append(args, limit, f.Offset)
	var out []DocumentAreaView
	err := s.each(ctx, `
SELECT a.id, a.document_id, a.layer, a.name, a.status, a.origin, a.evidence, a.score, a.created_at, a.decided_at, a.decided_by,
       d.external_id, d.title, d.doc_type
FROM document_area a JOIN document d ON d.id = a.document_id
WHERE `+where+`
ORDER BY CASE a.status WHEN 'suggested' THEN 0 WHEN 'approved' THEN 1 ELSE 2 END, a.score DESC, d.external_id DESC,
         CASE a.layer WHEN 'council_district' THEN 0 WHEN 'neighborhood' THEN 1 WHEN 'area' THEN 2 ELSE 3 END, a.name
LIMIT ? OFFSET ?`, args, func(r *sql.Rows) error {
		var v DocumentAreaView
		var created, decided string
		if err := r.Scan(&v.ID, &v.DocumentID, &v.Layer, &v.Name, &v.Status, &v.Origin, &v.Evidence, &v.Score,
			&created, &decided, &v.DecidedBy, &v.Number, &v.Title, &v.DocType); err != nil {
			return err
		}
		v.CreatedAt, v.DecidedAt = timeOf(created), timeOf(decided)
		out = append(out, v)
		return nil
	})
	return out, err
}

// AreaCounts counts document areas by status.
func (s *Store) AreaCounts(ctx context.Context) (map[string]int, error) {
	out := map[string]int{}
	err := s.each(ctx, `SELECT status, count(*) FROM document_area GROUP BY status`, nil, func(r *sql.Rows) error {
		var st string
		var n int
		if err := r.Scan(&st, &n); err != nil {
			return err
		}
		out[st] = n
		return nil
	})
	return out, err
}

// AreaFacet is an approved area with how many documents are linked to it.
type AreaFacet struct {
	Layer     string
	Name      string
	Documents int
}

// ApprovedAreas lists every area with at least one approved document.
func (s *Store) ApprovedAreas(ctx context.Context) ([]AreaFacet, error) {
	var out []AreaFacet
	err := s.each(ctx, `
SELECT layer, name, count(*) FROM document_area WHERE status = 'approved' GROUP BY layer, name
ORDER BY CASE layer WHEN 'council_district' THEN 0 WHEN 'neighborhood' THEN 1 WHEN 'area' THEN 2 ELSE 3 END, name`, nil, func(r *sql.Rows) error {
		var f AreaFacet
		if err := r.Scan(&f.Layer, &f.Name, &f.Documents); err != nil {
			return err
		}
		out = append(out, f)
		return nil
	})
	return out, err
}
