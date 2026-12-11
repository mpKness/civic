package auth

import (
	"sync"
	"time"
)

// Limiter limits sign-in attempts. Each client gets PerClient attempts per
// Window; a successful sign-in resets its count. On top of that, all clients
// together share a bucket of GlobalBurst attempts that refills one attempt
// every GlobalEvery, so guessing from many addresses is slow too.
type Limiter struct {
	PerClient   int
	Window      time.Duration
	GlobalBurst int
	GlobalEvery time.Duration

	now func() time.Time

	mu      sync.Mutex
	clients map[string]*clientAttempts
	tokens  float64
	last    time.Time
}

type clientAttempts struct {
	first time.Time
	n     int
}

const maxClients = 10_000

// NewLimiter returns the default limits: 5 attempts per client per 15
// minutes, and 20 attempts at once across all clients, refilling one every
// 6 seconds.
func NewLimiter() *Limiter {
	return &Limiter{PerClient: 5, Window: 15 * time.Minute, GlobalBurst: 20, GlobalEvery: 6 * time.Second,
		now: time.Now, clients: map[string]*clientAttempts{}}
}

// Allow records an attempt from client and reports whether it may go ahead.
// When it may not, retry says how long to wait.
func (l *Limiter) Allow(client string) (ok bool, retry time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	if l.last.IsZero() {
		l.tokens, l.last = float64(l.GlobalBurst), now
	} else {
		l.tokens = min(float64(l.GlobalBurst), l.tokens+float64(now.Sub(l.last))/float64(l.GlobalEvery))
		l.last = now
	}

	c := l.clients[client]
	if c != nil && now.Sub(c.first) >= l.Window {
		delete(l.clients, client)
		c = nil
	}
	if c != nil && c.n >= l.PerClient {
		return false, c.first.Add(l.Window).Sub(now)
	}
	if l.tokens < 1 {
		return false, time.Duration((1 - l.tokens) * float64(l.GlobalEvery))
	}
	l.tokens--
	if c == nil {
		if len(l.clients) >= maxClients {
			l.pruneLocked(now)
		}
		c = &clientAttempts{first: now}
		l.clients[client] = c
	}
	c.n++
	return true, 0
}

// Success clears client's attempts after it signs in.
func (l *Limiter) Success(client string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.clients, client)
}

func (l *Limiter) pruneLocked(now time.Time) {
	for k, c := range l.clients {
		if now.Sub(c.first) >= l.Window {
			delete(l.clients, k)
		}
	}
	if len(l.clients) >= maxClients {
		// Still full of live entries: forget them all rather than grow
		// without bound. The global bucket still applies.
		l.clients = map[string]*clientAttempts{}
	}
}
