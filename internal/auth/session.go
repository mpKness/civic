package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"sync"
	"time"
)

// Sessions keeps signed-in admin sessions in memory. Restarting the server
// signs everyone out. Only a hash of each token is kept, so the map itself
// holds nothing that could be replayed.
type Sessions struct {
	ttl time.Duration
	now func() time.Time

	mu   sync.Mutex
	byID map[[32]byte]time.Time // token hash -> expiry
}

// MaxSessions caps how many sessions are kept; the oldest go first.
const MaxSessions = 100

// NewSessions returns a store whose sessions last ttl.
func NewSessions(ttl time.Duration) *Sessions {
	return &Sessions{ttl: ttl, now: time.Now, byID: map[[32]byte]time.Time{}}
}

// TTL is how long a new session lasts.
func (s *Sessions) TTL() time.Duration { return s.ttl }

// Create starts a session and returns its token.
func (s *Sessions) Create() (string, time.Time, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", time.Time{}, err
	}
	token := base64.RawURLEncoding.EncodeToString(b)
	now := s.now()
	exp := now.Add(s.ttl)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pruneLocked(now)
	for len(s.byID) >= MaxSessions {
		var oldest [32]byte
		var at time.Time
		for k, e := range s.byID {
			if at.IsZero() || e.Before(at) {
				oldest, at = k, e
			}
		}
		delete(s.byID, oldest)
	}
	s.byID[sha256.Sum256([]byte(token))] = exp
	return token, exp, nil
}

// Valid reports whether token names a live session.
func (s *Sessions) Valid(token string) bool {
	if token == "" {
		return false
	}
	k := sha256.Sum256([]byte(token))
	s.mu.Lock()
	defer s.mu.Unlock()
	exp, ok := s.byID[k]
	if !ok {
		return false
	}
	if !s.now().Before(exp) {
		delete(s.byID, k)
		return false
	}
	return true
}

// Delete ends a session.
func (s *Sessions) Delete(token string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.byID, sha256.Sum256([]byte(token)))
}

func (s *Sessions) pruneLocked(now time.Time) {
	for k, exp := range s.byID {
		if !now.Before(exp) {
			delete(s.byID, k)
		}
	}
}
