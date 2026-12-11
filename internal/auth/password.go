// Package auth signs in civic's single admin: a password hash checked with
// PBKDF2, random session tokens kept in memory, and a limit on sign-in
// attempts.
package auth

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

const (
	scheme = "pbkdf2-sha256"
	// DefaultIterations follows OWASP's 2023 advice for PBKDF2-HMAC-SHA256.
	DefaultIterations = 600_000
	saltLen           = 16
	keyLen            = 32
	minIterations     = 100_000
)

// MinPasswordLength is the shortest password HashPassword accepts.
const MinPasswordLength = 12

// ErrBadHash means a stored hash could not be read.
var ErrBadHash = errors.New("password hash must look like pbkdf2-sha256:<iterations>:<salt>:<key> (make one with `civic hash-password`)")

// Hash is a parsed password hash. Its text form uses colons, not dollar
// signs, so it can be pasted into shells, .env files and compose files
// without escaping:
//
//	pbkdf2-sha256:600000:<base64url salt>:<base64url key>
type Hash struct {
	iter int
	salt []byte
	key  []byte
}

// HashPassword returns the text form of a new hash of password.
func HashPassword(password string) (string, error) {
	if len([]rune(password)) < MinPasswordLength {
		return "", fmt.Errorf("password must be at least %d characters", MinPasswordLength)
	}
	salt := make([]byte, saltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	h, err := derive(password, salt, DefaultIterations)
	if err != nil {
		return "", err
	}
	return h.String(), nil
}

// NewHash hashes password in memory, for a password given in plain text.
// Unlike HashPassword it accepts short passwords, so a weak one still works
// locally; callers should warn about it.
func NewHash(password string) (*Hash, error) {
	if password == "" {
		return nil, errors.New("empty password")
	}
	salt := make([]byte, saltLen)
	if _, err := rand.Read(salt); err != nil {
		return nil, err
	}
	return derive(password, salt, DefaultIterations)
}

func derive(password string, salt []byte, iter int) (*Hash, error) {
	key, err := pbkdf2.Key(sha256.New, password, salt, iter, keyLen)
	if err != nil {
		return nil, err
	}
	return &Hash{iter: iter, salt: salt, key: key}, nil
}

// ParseHash reads the text form made by HashPassword.
func ParseHash(s string) (*Hash, error) {
	parts := strings.Split(strings.TrimSpace(s), ":")
	if len(parts) != 4 || parts[0] != scheme {
		return nil, ErrBadHash
	}
	iter, err := strconv.Atoi(parts[1])
	if err != nil || iter < minIterations || iter > 50_000_000 {
		return nil, ErrBadHash
	}
	salt, err1 := base64.RawURLEncoding.DecodeString(parts[2])
	key, err2 := base64.RawURLEncoding.DecodeString(parts[3])
	if err1 != nil || err2 != nil || len(salt) < 8 || len(key) != keyLen {
		return nil, ErrBadHash
	}
	return &Hash{iter: iter, salt: salt, key: key}, nil
}

// String returns the text form.
func (h *Hash) String() string {
	return fmt.Sprintf("%s:%d:%s:%s", scheme, h.iter,
		base64.RawURLEncoding.EncodeToString(h.salt), base64.RawURLEncoding.EncodeToString(h.key))
}

// Verify reports whether password matches. It takes the same time whatever
// the answer.
func (h *Hash) Verify(password string) bool {
	got, err := pbkdf2.Key(sha256.New, password, h.salt, h.iter, keyLen)
	if err != nil {
		return false
	}
	return subtle.ConstantTimeCompare(got, h.key) == 1
}
