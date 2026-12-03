// Package rawstore keeps the raw bytes of everything civic fetches, addressed
// by SHA-256. Identical refetches are stored once. Large files (council PDFs
// can be 70 MB) stay out of SQLite this way.
package rawstore

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// Store is a directory of blobs laid out as <root>/ab/cd/<sha256>.
type Store struct {
	root string
}

// New returns a store rooted at dir, creating it if needed.
func New(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	return &Store{root: dir}, nil
}

// Sum returns the hex SHA-256 of data.
func Sum(data []byte) string {
	h := sha256.Sum256(data)
	return hex.EncodeToString(h[:])
}

// Path returns where the blob with the given hash lives.
func (s *Store) Path(sum string) string {
	if len(sum) < 4 {
		return filepath.Join(s.root, "_bad", sum)
	}
	return filepath.Join(s.root, sum[:2], sum[2:4], sum)
}

// Put stores data and returns its hash. Writing is atomic (temp file + rename).
func (s *Store) Put(data []byte) (string, error) {
	sum := Sum(data)
	p := s.Path(sum)
	if _, err := os.Stat(p); err == nil {
		return sum, nil
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return "", err
	}
	tmp, err := os.CreateTemp(filepath.Dir(p), ".tmp-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return "", err
	}
	if err := tmp.Close(); err != nil {
		return "", err
	}
	if err := os.Rename(tmp.Name(), p); err != nil {
		return "", err
	}
	return sum, nil
}

// ErrMissing is returned when a blob is not in the store.
var ErrMissing = errors.New("rawstore: blob missing")

// Get returns the blob with the given hash and verifies it.
func (s *Store) Get(sum string) ([]byte, error) {
	data, err := os.ReadFile(s.Path(sum))
	if errors.Is(err, os.ErrNotExist) {
		return nil, ErrMissing
	}
	if err != nil {
		return nil, err
	}
	if got := Sum(data); got != sum {
		return nil, fmt.Errorf("rawstore: blob %s is corrupt (hash %s)", sum, got)
	}
	return data, nil
}
