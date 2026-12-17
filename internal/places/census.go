package places

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/mpKness/civic/internal/store"
)

// Geocoder turns a one-line address into a point. A result with Matched
// false means the address was looked up and not found; an error means the
// lookup itself failed and should be retried later.
type Geocoder interface {
	Name() string
	Geocode(ctx context.Context, address string) (store.Geocode, error)
}

// CensusURL is the US Census Bureau's one-line address geocoder. It is free,
// needs no key, and covers street addresses (not intersections).
const CensusURL = "https://geocoding.geo.census.gov/geocoder/locations/onelineaddress"

// Census looks addresses up with the US Census geocoder, one request at a
// time with a pause between them.
type Census struct {
	URL       string // default CensusURL
	Client    *http.Client
	UserAgent string
	Interval  time.Duration // pause between requests; default 1s

	mu   sync.Mutex
	last time.Time
}

// Name implements Geocoder.
func (*Census) Name() string { return "census" }

type censusResponse struct {
	Result struct {
		AddressMatches []struct {
			MatchedAddress string `json:"matchedAddress"`
			Coordinates    struct {
				X float64 `json:"x"`
				Y float64 `json:"y"`
			} `json:"coordinates"`
		} `json:"addressMatches"`
	} `json:"result"`
}

// Geocode implements Geocoder.
func (c *Census) Geocode(ctx context.Context, address string) (store.Geocode, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	interval := c.Interval
	if interval == 0 {
		interval = time.Second
	}
	if wait := time.Until(c.last.Add(interval)); wait > 0 {
		select {
		case <-time.After(wait):
		case <-ctx.Done():
			return store.Geocode{}, ctx.Err()
		}
	}
	defer func() { c.last = time.Now() }()

	base := c.URL
	if base == "" {
		base = CensusURL
	}
	q := url.Values{"address": {address}, "benchmark": {"Public_AR_Current"}, "format": {"json"}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"?"+q.Encode(), nil)
	if err != nil {
		return store.Geocode{}, err
	}
	if c.UserAgent != "" {
		req.Header.Set("User-Agent", c.UserAgent)
	}
	req.Header.Set("Accept", "application/json")
	client := c.Client
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		return store.Geocode{}, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return store.Geocode{}, err
	}
	if resp.StatusCode != http.StatusOK {
		return store.Geocode{}, fmt.Errorf("census geocoder: HTTP %d", resp.StatusCode)
	}
	var cr censusResponse
	if err := json.Unmarshal(body, &cr); err != nil {
		return store.Geocode{}, fmt.Errorf("census geocoder: %w", err)
	}
	g := store.Geocode{Query: address, Source: c.Name()}
	if m := cr.Result.AddressMatches; len(m) > 0 {
		g.Matched, g.Lon, g.Lat, g.Address = true, m[0].Coordinates.X, m[0].Coordinates.Y, strings.TrimSpace(m[0].MatchedAddress)
	}
	return g, nil
}
