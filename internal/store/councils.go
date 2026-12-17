package store

import (
	"context"
	"database/sql"

	"github.com/mpKness/civic/internal/model"
)

// Council is a government's top-level council, which the web UI lets people
// switch between.
type Council struct {
	Body         model.Body
	Jurisdiction model.Jurisdiction
	Adapters     []string // adapters whose documents belong to the jurisdiction
}

// Councils lists top-level council bodies that have members or meetings, in
// the order their governments were first stored (Portland first).
func (s *Store) Councils(ctx context.Context) ([]Council, error) {
	var out []Council
	err := s.each(ctx, `
		SELECT b.id, b.jurisdiction_id, b.slug, b.name, b.kind, j.slug, j.name, j.kind
		FROM body b JOIN jurisdiction j ON j.id = b.jurisdiction_id
		WHERE b.parent_id IS NULL AND b.kind = 'council'
			AND (EXISTS (SELECT 1 FROM membership m WHERE m.body_id = b.id) OR EXISTS (SELECT 1 FROM meeting m WHERE m.body_id = b.id))
		ORDER BY j.id, b.id`, nil, func(r *sql.Rows) error {
		var c Council
		if err := r.Scan(&c.Body.ID, &c.Body.JurisdictionID, &c.Body.Slug, &c.Body.Name, &c.Body.Kind,
			&c.Jurisdiction.Slug, &c.Jurisdiction.Name, &c.Jurisdiction.Kind); err != nil {
			return err
		}
		c.Jurisdiction.ID = c.Body.JurisdictionID
		out = append(out, c)
		return nil
	})
	if err != nil {
		return nil, err
	}
	for i := range out {
		err := s.each(ctx, `SELECT adapter_id FROM document WHERE jurisdiction_id = ? GROUP BY adapter_id
			UNION SELECT DISTINCT sr.adapter_id FROM meeting m JOIN source_record sr ON sr.id = m.source_record_id WHERE m.body_id = ?`,
			[]any{out[i].Jurisdiction.ID, out[i].Body.ID}, func(r *sql.Rows) error {
				var a string
				if err := r.Scan(&a); err != nil {
					return err
				}
				out[i].Adapters = append(out[i].Adapters, a)
				return nil
			})
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}
