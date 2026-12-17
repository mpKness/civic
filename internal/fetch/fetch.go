// Package fetch is the only code in civic that touches the network.
//
// Every request is polite by construction: it carries an identifying
// User-Agent, waits at least MinInterval since the previous request to the
// same host, checks robots.txt first, and is served from the local cache when
// a recent copy exists (with a conditional GET otherwise). Every response,
// including errors, is saved as a SourceRecord with its raw body, so parsing
// can always be redone offline.
package fetch

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/temoto/robotstxt"

	"github.com/mpKness/civic/internal/model"
	"github.com/mpKness/civic/internal/rawstore"
	"github.com/mpKness/civic/internal/store"
)

// DefaultUserAgent identifies civic. Deployments should set a contact URL.
const DefaultUserAgent = "civic/0.1 (+https://github.com/mpKness/civic)"

// Options configures a Client. Zero values get sensible defaults.
type Options struct {
	UserAgent    string        // must identify the client and a contact URL
	MinInterval  time.Duration // minimum gap between requests to one host (default 2s)
	Jitter       time.Duration // extra random delay up to this (default 500ms)
	PageTTL      time.Duration // serve cached copies younger than this (default 24h)
	RobotsTTL    time.Duration // how long robots.txt is trusted (default 24h)
	MaxBodyBytes int64         // refuse bodies larger than this (default 256 MiB)
	Retries      int           // retries for dropped connections and 429/5xx (default 2; negative disables)
	RetryBackoff time.Duration // first retry delay, growing linearly (default 5s)
	HTTPClient   *http.Client
	Logger       *slog.Logger

	// For tests.
	Now   func() time.Time
	Sleep func(context.Context, time.Duration) error
}

// Request describes one fetch.
type Request struct {
	URL       string
	AdapterID string
	PageKind  string
	Refresh   bool          // ignore the cache (still sends conditional headers)
	TTL       time.Duration // 0: Options.PageTTL; negative: cached copies never expire
	Accept    string        // replaces the default Accept header when set
	UserAgent string        // replaces Options.UserAgent for this request when set
}

// Result is a fetched (or cached) resource.
type Result struct {
	Record    model.SourceRecord
	Body      []byte
	FromCache bool // served from the store without any request
}

// ErrDisallowed is returned when robots.txt forbids the URL.
var ErrDisallowed = errors.New("fetch: disallowed by robots.txt")

// HTTPError is returned for non-2xx responses. The response is still stored.
type HTTPError struct {
	Status int
	URL    string
	Record model.SourceRecord
}

func (e *HTTPError) Error() string { return fmt.Sprintf("fetch %s: HTTP %d", e.URL, e.Status) }

// Client fetches politely and records everything.
type Client struct {
	opts  Options
	store *store.Store
	raw   *rawstore.Store

	mu    sync.Mutex
	hosts map[string]*hostState
}

type hostState struct {
	mu        sync.Mutex // serializes requests to the host
	last      time.Time
	robots    *robotstxt.RobotsData
	robotsAt  time.Time
	robotsErr error
}

// New returns a client that records into st and raw.
func New(st *store.Store, raw *rawstore.Store, opts Options) *Client {
	if opts.UserAgent == "" {
		opts.UserAgent = DefaultUserAgent
	}
	if opts.MinInterval == 0 {
		opts.MinInterval = 2 * time.Second
	}
	if opts.Jitter == 0 {
		opts.Jitter = 500 * time.Millisecond
	}
	if opts.PageTTL == 0 {
		opts.PageTTL = 24 * time.Hour
	}
	if opts.RobotsTTL == 0 {
		opts.RobotsTTL = 24 * time.Hour
	}
	if opts.MaxBodyBytes == 0 {
		opts.MaxBodyBytes = 256 << 20
	}
	if opts.Retries == 0 {
		opts.Retries = 2
	} else if opts.Retries < 0 {
		opts.Retries = 0
	}
	if opts.RetryBackoff == 0 {
		opts.RetryBackoff = 5 * time.Second
	}
	if opts.HTTPClient == nil {
		opts.HTTPClient = &http.Client{Timeout: 5 * time.Minute}
	}
	if opts.Logger == nil {
		opts.Logger = slog.New(slog.DiscardHandler)
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if opts.Sleep == nil {
		opts.Sleep = sleepCtx
	}
	return &Client{opts: opts, store: st, raw: raw, hosts: map[string]*hostState{}}
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return nil
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

func (c *Client) host(h string) *hostState {
	c.mu.Lock()
	defer c.mu.Unlock()
	hs, ok := c.hosts[h]
	if !ok {
		hs = &hostState{}
		c.hosts[h] = hs
	}
	return hs
}

// Cached returns the latest stored copy of url without any network access.
func (c *Client) Cached(ctx context.Context, rawURL string) (*Result, error) {
	rec, err := c.store.LatestSourceRecord(ctx, rawURL)
	if err != nil {
		return nil, err
	}
	body, err := c.raw.Get(rec.SHA256)
	if err != nil {
		return nil, err
	}
	return &Result{Record: rec, Body: body, FromCache: true}, nil
}

// Get fetches req.URL, honoring the cache, robots.txt and the rate limit.
func (c *Client) Get(ctx context.Context, req Request) (*Result, error) {
	u, err := url.Parse(req.URL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, fmt.Errorf("fetch: bad url %q", req.URL)
	}
	u.Fragment = ""
	target := u.String()

	ttl := req.TTL
	if ttl == 0 {
		ttl = c.opts.PageTTL
	}
	prev, prevErr := c.store.LatestSourceRecord(ctx, target)
	havePrev := prevErr == nil
	if prevErr != nil && !errors.Is(prevErr, store.ErrNotFound) {
		return nil, prevErr
	}
	if havePrev && !req.Refresh && (ttl < 0 || c.opts.Now().Sub(prev.FetchedAt) < ttl) {
		if body, err := c.raw.Get(prev.SHA256); err == nil {
			c.opts.Logger.Debug("cache hit", "url", target)
			return &Result{Record: prev, Body: body, FromCache: true}, nil
		}
	}

	hs := c.host(u.Host)
	hs.mu.Lock()
	defer hs.mu.Unlock()

	ua := c.opts.UserAgent
	if req.UserAgent != "" {
		ua = req.UserAgent
	}
	if err := c.checkRobots(ctx, u, hs, ua); err != nil {
		return nil, err
	}
	header := http.Header{}
	header.Set("User-Agent", ua)
	header.Set("Accept", "text/html,application/xhtml+xml,application/json;q=0.9,*/*;q=0.8")
	if req.Accept != "" {
		header.Set("Accept", req.Accept)
	}
	if havePrev {
		if prev.ETag != "" {
			header.Set("If-None-Match", prev.ETag)
		}
		if prev.LastModified != "" {
			header.Set("If-Modified-Since", prev.LastModified)
		}
	}
	resp, body, err := c.roundTrip(ctx, hs, target, header)
	if err != nil {
		return nil, err
	}

	rec := model.SourceRecord{
		URL:          target,
		FinalURL:     resp.Request.URL.String(),
		FetchedAt:    c.opts.Now().UTC(),
		HTTPStatus:   resp.StatusCode,
		ContentType:  resp.Header.Get("Content-Type"),
		ETag:         resp.Header.Get("ETag"),
		LastModified: resp.Header.Get("Last-Modified"),
		AdapterID:    req.AdapterID,
		PageKind:     req.PageKind,
	}

	if resp.StatusCode == http.StatusNotModified && havePrev {
		cached, err := c.raw.Get(prev.SHA256)
		if err == nil {
			rec.SHA256, rec.Size = prev.SHA256, prev.Size
			if rec.ContentType == "" {
				rec.ContentType = prev.ContentType
			}
			if rec.ETag == "" {
				rec.ETag = prev.ETag
			}
			if rec.LastModified == "" {
				rec.LastModified = prev.LastModified
			}
			if rec.FinalURL == target && prev.FinalURL != "" {
				rec.FinalURL = prev.FinalURL
			}
			if err := c.store.InsertSourceRecord(ctx, &rec); err != nil {
				return nil, err
			}
			return &Result{Record: rec, Body: cached}, nil
		}
		return nil, fmt.Errorf("fetch %s: server says not modified but the cached copy is missing (%v); retry with Refresh", target, err)
	}

	sum, err := c.raw.Put(body)
	if err != nil {
		return nil, err
	}
	rec.SHA256, rec.Size = sum, int64(len(body))
	if err := c.store.InsertSourceRecord(ctx, &rec); err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return &Result{Record: rec, Body: body}, &HTTPError{Status: resp.StatusCode, URL: target, Record: rec}
	}
	return &Result{Record: rec, Body: body}, nil
}

// roundTrip waits for the rate limit, sends the request and reads the
// body. Dropped connections and 429/502/503/504 responses are retried up to
// Options.Retries times with growing backoff (honoring Retry-After).
// Caller holds hs.mu.
func (c *Client) roundTrip(ctx context.Context, hs *hostState, target string, header http.Header) (*http.Response, []byte, error) {
	var lastErr error
	for attempt := 0; ; attempt++ {
		if err := c.wait(ctx, hs); err != nil {
			return nil, nil, err
		}
		hreq, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
		if err != nil {
			return nil, nil, err
		}
		hreq.Header = header.Clone()
		c.opts.Logger.Info("GET", "url", target, "attempt", attempt+1)
		resp, err := c.opts.HTTPClient.Do(hreq)
		var body []byte
		if err == nil {
			body, err = io.ReadAll(io.LimitReader(resp.Body, c.opts.MaxBodyBytes+1))
			resp.Body.Close()
			if err == nil && int64(len(body)) > c.opts.MaxBodyBytes {
				return nil, nil, fmt.Errorf("fetch %s: body exceeds %d bytes", target, c.opts.MaxBodyBytes)
			}
		}
		hs.last = c.opts.Now()
		if ctx.Err() != nil {
			return nil, nil, ctx.Err()
		}
		retryAfter := time.Duration(0)
		switch {
		case err != nil:
			lastErr = fmt.Errorf("fetch %s: %w", target, err)
		case resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == http.StatusBadGateway ||
			resp.StatusCode == http.StatusServiceUnavailable || resp.StatusCode == http.StatusGatewayTimeout:
			lastErr = fmt.Errorf("fetch %s: HTTP %d", target, resp.StatusCode)
			if secs, perr := strconv.Atoi(resp.Header.Get("Retry-After")); perr == nil && secs > 0 {
				retryAfter = min(time.Duration(secs)*time.Second, 2*time.Minute)
			}
			if attempt >= c.opts.Retries {
				return resp, body, nil // give up; the caller records the error response
			}
		default:
			return resp, body, nil
		}
		if attempt >= c.opts.Retries {
			return nil, nil, lastErr
		}
		backoff := max(retryAfter, time.Duration(attempt+1)*c.opts.RetryBackoff)
		c.opts.Logger.Warn("retrying", "url", target, "err", lastErr, "in", backoff)
		if err := c.opts.Sleep(ctx, backoff); err != nil {
			return nil, nil, err
		}
	}
}

// wait blocks until the host's rate limit allows another request.
// Caller holds hs.mu.
func (c *Client) wait(ctx context.Context, hs *hostState) error {
	if hs.last.IsZero() {
		return nil
	}
	gap := c.opts.MinInterval
	if c.opts.Jitter > 0 {
		gap += time.Duration(rand.Int64N(int64(c.opts.Jitter)))
	}
	return c.opts.Sleep(ctx, gap-c.opts.Now().Sub(hs.last))
}

// checkRobots fetches robots.txt for u's host if needed and tests u.
// Caller holds hs.mu.
func (c *Client) checkRobots(ctx context.Context, u *url.URL, hs *hostState, ua string) error {
	if hs.robotsAt.IsZero() || c.opts.Now().Sub(hs.robotsAt) > c.opts.RobotsTTL {
		if err := c.wait(ctx, hs); err != nil {
			return err
		}
		hs.robots, hs.robotsErr = c.fetchRobots(ctx, u, ua)
		hs.robotsAt = c.opts.Now()
		hs.last = c.opts.Now()
	}
	if hs.robotsErr != nil {
		return fmt.Errorf("%w (%s unavailable: %v)", ErrDisallowed, u.Host, hs.robotsErr)
	}
	path := u.EscapedPath()
	if path == "" {
		path = "/"
	}
	if u.RawQuery != "" {
		path += "?" + u.RawQuery
	}
	if !hs.robots.TestAgent(path, agentToken(ua)) {
		return fmt.Errorf("%w: %s", ErrDisallowed, u.String())
	}
	return nil
}

// fetchRobots follows RFC 9309: a 4xx means no restrictions; a 5xx or
// network failure means assume everything is disallowed.
func (c *Client) fetchRobots(ctx context.Context, u *url.URL, ua string) (*robotstxt.RobotsData, error) {
	ru := url.URL{Scheme: u.Scheme, Host: u.Host, Path: "/robots.txt"}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, ru.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", ua)
	c.opts.Logger.Info("GET", "url", ru.String())
	resp, err := c.opts.HTTPClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 512<<10))
	if err != nil {
		return nil, err
	}
	switch {
	case resp.StatusCode >= 500:
		return nil, fmt.Errorf("robots.txt HTTP %d", resp.StatusCode)
	case resp.StatusCode >= 400:
		return robotstxt.FromString("")
	}
	return robotstxt.FromBytes(body)
}

// agentToken returns the product token of a User-Agent ("civic/0.1 (...)" -> "civic").
func agentToken(ua string) string {
	tok, _, _ := strings.Cut(ua, "/")
	tok, _, _ = strings.Cut(tok, " ")
	return tok
}
