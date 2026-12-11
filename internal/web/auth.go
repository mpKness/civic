package web

import (
	"encoding/json"
	"math"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/mpKness/civic/internal/privacy"
)

// Signing in. The public reads everything without an account; one admin,
// who knows the password, can also run crawls, review suggestions and see
// the Status page.

const sessionCookie = "civic_session"

// SessionTTL is how long a sign-in lasts.
const SessionTTL = 30 * 24 * time.Hour

type loginJSON struct {
	Password string `json:"password"`
}

// isAdmin reports whether r carries a live admin session.
func (s *Server) isAdmin(r *http.Request) bool {
	if s.password == nil {
		return false
	}
	c, err := r.Cookie(sessionCookie)
	return err == nil && s.sessions.Valid(c.Value)
}

// adminOnly refuses requests without an admin session.
func (s *Server) adminOnly(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.isAdmin(r) {
			s.needAdmin(w)
			return
		}
		h(w, r)
	}
}

func (s *Server) needAdmin(w http.ResponseWriter) {
	if s.password == nil {
		writeError(w, http.StatusForbidden, "admin sign-in is not set up on this server (set CIVIC_ADMIN_PASSWORD_HASH)")
		return
	}
	writeError(w, http.StatusUnauthorized, "sign in as admin to use this")
}

// policyFor returns the testimony policy for r: the configured one for the
// admin, and the default (private names withheld) for everyone else.
func (s *Server) policyFor(r *http.Request) privacy.Policy {
	if s.isAdmin(r) {
		return s.policy
	}
	return privacy.Default{}
}

// clientIP names the client for the sign-in limits. Behind a proxy every
// request comes from the proxy, so the header it sets can be used instead.
func (s *Server) clientIP(r *http.Request) string {
	if s.clientIPHeader != "" {
		if v := r.Header.Get(s.clientIPHeader); v != "" {
			// X-Forwarded-For lists every hop; the last one was added by
			// the proxy in front of us, the rest can be forged.
			parts := strings.Split(v, ",")
			if ip := strings.TrimSpace(parts[len(parts)-1]); ip != "" {
				return ip
			}
		}
	}
	if h, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		return h
	}
	return r.RemoteAddr
}

// secureRequest reports whether the browser reached us over HTTPS, directly
// or through a proxy that says so.
func secureRequest(r *http.Request) bool {
	return r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
}

// POST /api/login {"password":"..."}
func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	if s.password == nil {
		s.needAdmin(w)
		return
	}
	ip := s.clientIP(r)
	if ok, retry := s.limiter.Allow(ip); !ok {
		secs := int(math.Ceil(retry.Seconds()))
		w.Header().Set("Retry-After", strconv.Itoa(secs))
		s.log.Warn("sign-in refused: too many attempts", "client", ip)
		writeError(w, http.StatusTooManyRequests, "too many sign-in attempts; try again in "+waitText(retry))
		return
	}
	var in loginJSON
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil {
		s.badRequest(w, "invalid JSON")
		return
	}
	if !s.password.Verify(in.Password) {
		s.log.Warn("sign-in failed", "client", ip)
		writeError(w, http.StatusUnauthorized, "wrong password")
		return
	}
	s.limiter.Success(ip)
	token, exp, err := s.sessions.Create()
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: token, Path: "/", Expires: exp, MaxAge: int(time.Until(exp).Seconds()),
		HttpOnly: true, Secure: secureRequest(r), SameSite: http.SameSiteStrictMode})
	s.log.Info("admin signed in", "client", ip)
	writeJSON(w, http.StatusOK, s.configFor(true))
}

// POST /api/logout
func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(sessionCookie); err == nil {
		s.sessions.Delete(c.Value)
	}
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: "", Path: "/", MaxAge: -1,
		HttpOnly: true, Secure: secureRequest(r), SameSite: http.SameSiteStrictMode})
	writeJSON(w, http.StatusOK, s.configFor(false))
}

func waitText(d time.Duration) string {
	if d < time.Minute {
		n := max(1, int(math.Ceil(d.Seconds())))
		return plural(n, "second", "seconds")
	}
	n := int(math.Ceil(d.Minutes()))
	return plural(n, "minute", "minutes")
}
