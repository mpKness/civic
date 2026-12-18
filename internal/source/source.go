// Package source defines the interface every city or body adapter
// implements.
//
// Adapters are pure: they plan which URLs to fetch and turn stored records
// into model data. They never perform HTTP themselves; the ingester does all
// fetching through package fetch, so politeness rules apply to every adapter
// uniformly and any record can be re-parsed offline.
package source

import (
	"fmt"
	"net/url"
	"time"

	"github.com/mpKness/civic/internal/model"
)

// PageKind is an adapter-defined classification of a URL.
type PageKind string

// Common page kinds. Adapters may define others.
const (
	KindDocument      PageKind = "document"
	KindDocumentIndex PageKind = "document_index"
	KindTestimony     PageKind = "testimony"
	KindAgenda        PageKind = "agenda"
	KindAgendaIndex   PageKind = "agenda_index" // lists of agendas
	KindFile          PageKind = "file"         // PDFs and other attachments
)

// Info describes an adapter.
type Info struct {
	ID           string // stable, e.g. "portland-council"
	Name         string
	Jurisdiction model.Jurisdiction
	Hosts        []string // hosts this adapter may fetch from
	// Accept, if set, replaces the fetcher's default Accept header for this
	// adapter's requests (e.g. "application/json" for a JSON API).
	Accept string
	// UserAgent, if set, replaces the fetcher's User-Agent for this source,
	// for hosts whose firewall refuses the default one.
	UserAgent string
}

// DiscoverQuery bounds a crawl. Since/Until are meeting dates; Until zero
// means no upper bound.
type DiscoverQuery struct {
	Since model.Date
	Until model.Date
	Now   time.Time
}

// Adapter is implemented by every source.
type Adapter interface {
	Info() Info
	// ParserVersion changes whenever parsing output changes, so stale
	// parses can be found and re-run.
	ParserVersion() string
	// Classify reports whether u belongs to this adapter and its kind.
	Classify(u *url.URL) (PageKind, bool)
	// Seeds returns the first URLs a crawl should fetch.
	Seeds(q DiscoverQuery) ([]string, error)
	// Parse turns one stored record into model data plus links. It must not
	// use the network. q is the active crawl window (zero for single fetches);
	// index parsers use it to decide whether to follow the next page.
	Parse(rec model.SourceRecord, body []byte, q DiscoverQuery) (*Result, error)
}

// Result is what one parse produced.
type Result struct {
	Documents []model.DocumentGraph
	Testimony []TestimonyBatch
	Links     []Link
	// Catalog holds documents seen on listing pages, fetched or not.
	Catalog []model.CatalogEntry
	// Agendas holds parsed agenda pages.
	Agendas []model.AgendaGraph
}

// Part is one extra stored response a Bundler needs to parse a record.
type Part struct {
	Record model.SourceRecord
	Body   []byte
}

// Bundler is implemented by adapters whose sources spread one document over
// several responses (an API's record, its history and each vote, say). The
// ingester fetches the parts through the same polite, recorded client, so
// every part is a source record and a reparse needs no network.
type Bundler interface {
	// Parts lists the URLs that rec needs besides itself. It is called
	// again with the parts fetched so far until it lists nothing new, so a
	// part may name further parts. A nil result means rec stands alone.
	Parts(rec model.SourceRecord, body []byte, have []Part) ([]string, error)
	// ParseBundle is Parse with the parts. Parts that could not be fetched
	// are missing from parts; the adapter decides whether that is an error.
	ParseBundle(rec model.SourceRecord, body []byte, parts []Part, q DiscoverQuery) (*Result, error)
}

// TestimonyBatch is testimony for one document, identified by the adapter's
// external ID for that document.
type TestimonyBatch struct {
	DocumentExternalID string
	DocumentURL        string // fallback when the page shows no ID: the document's canonical URL
	Items              []model.Testimony
}

// Link is a URL discovered while parsing.
type Link struct {
	URL    string
	Kind   PageKind
	Follow bool   // a crawl should fetch it now
	Note   string // e.g. the document number, for logs
}

// Registry finds the adapter for a URL.
type Registry struct {
	adapters []Adapter
}

// NewRegistry returns a registry of the given adapters.
func NewRegistry(as ...Adapter) *Registry { return &Registry{adapters: as} }

// ByID returns the adapter with the given ID.
func (r *Registry) ByID(id string) (Adapter, bool) {
	for _, a := range r.adapters {
		if a.Info().ID == id {
			return a, true
		}
	}
	return nil, false
}

// All returns every registered adapter.
func (r *Registry) All() []Adapter { return r.adapters }

// Match returns the adapter and page kind for rawURL.
func (r *Registry) Match(rawURL string) (Adapter, PageKind, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return nil, "", err
	}
	for _, a := range r.adapters {
		if k, ok := a.Classify(u); ok {
			return a, k, nil
		}
	}
	return nil, "", fmt.Errorf("no adapter recognizes %s", rawURL)
}

// RosterEntry seeds one person's membership on a body, with the names the
// source uses for them.
type RosterEntry struct {
	Name     string   `json:"name"`
	SortName string   `json:"sort_name"`
	Body     string   `json:"body"` // body name as the source writes it
	Role     string   `json:"role"`
	District string   `json:"district,omitempty"`
	Start    string   `json:"start"`         // YYYY-MM-DD
	End      string   `json:"end,omitempty"` // YYYY-MM-DD, empty if current
	Aliases  []string `json:"aliases"`       // e.g. surnames used in vote lists
	// Page is the person's official profile page, where their headshot is
	// taken from; PhotoCredit is shown with it. Both optional.
	Page        string `json:"page,omitempty"`
	PhotoCredit string `json:"photo_credit,omitempty"`
}

// Rostered is implemented by adapters that ship a roster of officials.
type Rostered interface {
	Roster() ([]RosterEntry, error)
}

// BodySpec says how to store a body named by the source.
type BodySpec struct {
	Slug       string
	Name       string
	Kind       string // council, committee, ...
	ParentName string // for committees: the parent body's name
}

// BodyResolver is implemented by adapters that know their bodies. Without
// it, bodies are stored by name with an unknown kind.
type BodyResolver interface {
	ResolveBody(name string) BodySpec
}
