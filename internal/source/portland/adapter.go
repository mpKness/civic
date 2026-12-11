// Package portland is the source adapter for Portland City Council documents
// and agendas published on www.portland.gov/council.
//
// Everything Portland-specific (URL shapes, CSS classes, wording such as
// "Moved by X and seconded by Y") lives in this package. It produces generic
// model types and never performs HTTP itself.
package portland

import (
	"fmt"
	"net/url"
	"strings"

	"github.com/mpKness/civic/internal/model"
	"github.com/mpKness/civic/internal/source"
)

// AdapterID is the stable ID of this adapter.
const AdapterID = "portland-council"

// Host is the site this adapter reads.
const Host = "www.portland.gov"

// BaseURL is the scheme and host every relative link resolves against.
const BaseURL = "https://" + Host

// Jurisdiction is the City of Portland.
var Jurisdiction = model.Jurisdiction{Slug: "portland-or", Name: "City of Portland, Oregon", Kind: "city"}

// Adapter implements source.Adapter for Portland council documents.
type Adapter struct{}

// New returns the adapter.
func New() *Adapter { return &Adapter{} }

// Info implements source.Adapter.
func (*Adapter) Info() source.Info {
	return source.Info{
		ID:           AdapterID,
		Name:         "Portland City Council documents",
		Jurisdiction: Jurisdiction,
		Hosts:        []string{Host},
	}
}

// ParserVersion implements source.Adapter. Bump when parse output changes.
func (*Adapter) ParserVersion() string { return "portland-council/3" }

// Classify implements source.Adapter.
func (*Adapter) Classify(u *url.URL) (source.PageKind, bool) {
	if u.Host != Host && u.Host != "portland.gov" {
		return "", false
	}
	p := strings.TrimSuffix(u.Path, "/")
	switch {
	case p == "/council/documents" || p == "/council/documents/past":
		return source.KindDocumentIndex, true
	case strings.HasPrefix(p, "/council/documents/"):
		if strings.HasSuffix(p, "/testimony") {
			return source.KindTestimony, true
		}
		if strings.Contains(p, "/testimony/") {
			return KindTestimonyItem, true
		}
		return source.KindDocument, true
	case p == "/council/agenda" || strings.HasPrefix(p, "/council/agenda/"):
		return classifyAgenda(p)
	case strings.HasPrefix(p, "/sites/default/files/council-documents/"),
		strings.HasPrefix(p, "/sites/default/files/council-amendments/"):
		return source.KindFile, true
	}
	return "", false
}

// Parse implements source.Adapter.
func (a *Adapter) Parse(rec model.SourceRecord, body []byte, q source.DiscoverQuery) (*source.Result, error) {
	u, err := url.Parse(firstNonEmpty(rec.FinalURL, rec.URL))
	if err != nil {
		return nil, err
	}
	kind, ok := a.Classify(u)
	if !ok {
		return nil, fmt.Errorf("portland: not a Portland council URL: %s", u)
	}
	switch kind {
	case source.KindDocument:
		g, links, err := ParseDocument(rec, body)
		if err != nil {
			return nil, err
		}
		return &source.Result{Documents: []model.DocumentGraph{*g}, Links: links}, nil
	case source.KindDocumentIndex:
		return ParseIndex(rec, body, q)
	case source.KindTestimony:
		return ParseTestimony(rec, body)
	case source.KindAgendaIndex:
		return ParseAgendaIndex(rec, body, q)
	case source.KindAgenda:
		return ParseAgenda(rec, body, q)
	default:
		// Files are stored but not parsed.
		return &source.Result{}, nil
	}
}

// Absolute resolves a link found on a portland.gov page.
func Absolute(href string) string {
	base, _ := url.Parse(BaseURL + "/")
	ref, err := url.Parse(strings.TrimSpace(href))
	if err != nil {
		return href
	}
	return base.ResolveReference(ref).String()
}

func firstNonEmpty(ss ...string) string {
	for _, s := range ss {
		if s != "" {
			return s
		}
	}
	return ""
}
