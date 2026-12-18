package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/mpKness/civic/internal/model"
)

// PhotoPage is a person's official profile page, where their headshot is.
type PhotoPage struct {
	PersonID  model.ID
	PageURL   string
	Credit    string
	HasPhoto  bool
	FetchedAt time.Time
}

// SetPhotoPage records the page a person's headshot is taken from. A stored
// photo is kept unless the page changed.
func (s *Store) SetPhotoPage(ctx context.Context, personID model.ID, pageURL, credit string) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO person_photo(person_id, page_url, credit) VALUES (?, ?, ?)
		ON CONFLICT(person_id) DO UPDATE SET
			credit = excluded.credit,
			image_url = CASE WHEN page_url = excluded.page_url THEN image_url ELSE '' END,
			content_type = CASE WHEN page_url = excluded.page_url THEN content_type ELSE '' END,
			data = CASE WHEN page_url = excluded.page_url THEN data ELSE NULL END,
			fetched_at = CASE WHEN page_url = excluded.page_url THEN fetched_at ELSE '' END,
			page_url = excluded.page_url`, personID, pageURL, credit)
	return err
}

// PhotoPages lists every recorded profile page.
func (s *Store) PhotoPages(ctx context.Context) ([]PhotoPage, error) {
	var out []PhotoPage
	err := s.each(ctx, `SELECT person_id, page_url, credit, data IS NOT NULL, fetched_at FROM person_photo ORDER BY person_id`, nil, func(r *sql.Rows) error {
		var p PhotoPage
		var at string
		if err := r.Scan(&p.PersonID, &p.PageURL, &p.Credit, &p.HasPhoto, &at); err != nil {
			return err
		}
		p.FetchedAt = timeOf(at)
		out = append(out, p)
		return nil
	})
	return out, err
}

// SavePhoto stores a person's headshot.
func (s *Store) SavePhoto(ctx context.Context, personID model.ID, imageURL, contentType string, data []byte, at time.Time) error {
	res, err := s.db.ExecContext(ctx, `UPDATE person_photo SET image_url = ?, content_type = ?, data = ?, fetched_at = ? WHERE person_id = ?`,
		imageURL, contentType, data, at.UTC().Format(time.RFC3339), personID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// Photo is a stored headshot.
type Photo struct {
	PageURL     string
	Credit      string
	ContentType string
	Data        []byte
	FetchedAt   time.Time
}

// PersonPhoto returns a person's stored headshot, or ErrNotFound.
func (s *Store) PersonPhoto(ctx context.Context, personID model.ID) (Photo, error) {
	var p Photo
	var at string
	err := s.db.QueryRowContext(ctx, `SELECT page_url, credit, content_type, data, fetched_at FROM person_photo
		WHERE person_id = ? AND data IS NOT NULL`, personID).Scan(&p.PageURL, &p.Credit, &p.ContentType, &p.Data, &at)
	if errors.Is(err, sql.ErrNoRows) {
		return p, ErrNotFound
	}
	p.FetchedAt = timeOf(at)
	return p, err
}
