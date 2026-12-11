package auth

import (
	"strings"
	"testing"
	"time"
)

func TestHashRoundTrip(t *testing.T) {
	text, err := HashPassword("correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(text, "$") {
		t.Errorf("hash %q has a dollar sign", text)
	}
	h, err := ParseHash(text)
	if err != nil {
		t.Fatal(err)
	}
	if !h.Verify("correct horse battery") {
		t.Error("right password rejected")
	}
	if h.Verify("correct horse battery ") || h.Verify("") {
		t.Error("wrong password accepted")
	}
	if h.String() != text {
		t.Errorf("String() = %q, want %q", h.String(), text)
	}
	other, _ := HashPassword("correct horse battery")
	if other == text {
		t.Error("two hashes of one password are equal; salt missing")
	}
}

func TestHashPasswordTooShort(t *testing.T) {
	if _, err := HashPassword("short"); err == nil {
		t.Error("short password accepted")
	}
}

func TestNewHash(t *testing.T) {
	h, err := NewHash("pw")
	if err != nil {
		t.Fatal(err)
	}
	if !h.Verify("pw") || h.Verify("px") {
		t.Error("NewHash verify")
	}
	if _, err := NewHash(""); err == nil {
		t.Error("empty password accepted")
	}
}

func TestParseHashRejects(t *testing.T) {
	for _, s := range []string{
		"", "secret", "pbkdf2-sha256:600000:abc", "bcrypt:10:c2FsdHNhbHQ:a2V5",
		"pbkdf2-sha256:10:c2FsdHNhbHRz:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA", // too few iterations
		"pbkdf2-sha256:600000:c2FsdHNhbHRz:AAAA",                                     // short key
		"pbkdf2-sha256:600000:!!:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA",
	} {
		if _, err := ParseHash(s); err == nil {
			t.Errorf("ParseHash(%q) succeeded", s)
		}
	}
}

func TestSessions(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	s := NewSessions(time.Hour)
	s.now = func() time.Time { return now }
	tok, exp, err := s.Create()
	if err != nil {
		t.Fatal(err)
	}
	if !exp.Equal(now.Add(time.Hour)) {
		t.Errorf("expiry = %v", exp)
	}
	if !s.Valid(tok) || s.Valid(tok+"x") || s.Valid("") {
		t.Error("Valid wrong")
	}
	now = now.Add(time.Hour)
	if s.Valid(tok) {
		t.Error("expired session valid")
	}
	tok2, _, _ := s.Create()
	s.Delete(tok2)
	if s.Valid(tok2) {
		t.Error("deleted session valid")
	}
	for range MaxSessions + 5 {
		s.Create()
	}
	if len(s.byID) > MaxSessions {
		t.Errorf("%d sessions kept", len(s.byID))
	}
}

func TestLimiterPerClient(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	l := NewLimiter()
	l.now = func() time.Time { return now }
	for i := range 5 {
		if ok, _ := l.Allow("a"); !ok {
			t.Fatalf("attempt %d refused", i+1)
		}
	}
	ok, retry := l.Allow("a")
	if ok || retry != 15*time.Minute {
		t.Errorf("6th attempt: ok=%v retry=%v", ok, retry)
	}
	if ok, _ := l.Allow("b"); !ok {
		t.Error("other client refused")
	}
	now = now.Add(15 * time.Minute)
	if ok, _ := l.Allow("a"); !ok {
		t.Error("refused after the window")
	}
	l.Success("a")
	for range 5 {
		if ok, _ := l.Allow("a"); !ok {
			t.Error("refused after a successful sign-in")
		}
	}
}

func TestLimiterGlobal(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	l := NewLimiter()
	l.now = func() time.Time { return now }
	for i := range 20 {
		if ok, _ := l.Allow(string(rune('a' + i))); !ok {
			t.Fatalf("attempt %d refused", i+1)
		}
	}
	ok, retry := l.Allow("z9")
	if ok || retry != 6*time.Second {
		t.Errorf("21st attempt: ok=%v retry=%v", ok, retry)
	}
	now = now.Add(6 * time.Second)
	if ok, _ := l.Allow("z9"); !ok {
		t.Error("refused after refill")
	}
}
