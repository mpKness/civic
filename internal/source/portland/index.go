package portland

import (
	"bytes"
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"github.com/PuerkitoBio/goquery"

	"github.com/mpKness/civic/internal/model"
	"github.com/mpKness/civic/internal/source"
)

// Index URLs. The site has no date filter: "past" lists finally-acted
// documents newest first by date of final disposition, and the main listing
// holds current documents by meeting date (plus unscheduled items).
const (
	UpcomingIndexURL = BaseURL + "/council/documents"
	PastIndexURL     = BaseURL + "/council/documents/past"
)

// Seeds implements source.Adapter: both document listings, first page,
// and the council's agenda page, which leads to every body's agendas.
func (*Adapter) Seeds(q source.DiscoverQuery) ([]string, error) {
	return []string{UpcomingIndexURL, PastIndexURL, AgendaHomeURL}, nil
}

// IndexEntry is one row of a documents listing.
type IndexEntry struct {
	URL            string
	Heading        string // link text: the number of a passed ordinance or resolution, else the short title
	Title          string
	DocType        string
	DocumentNumber string
	Disposition    string
	Date           model.Date // meeting date, final disposition date, or last action date
}

// ParseIndexEntries parses the rows of a listing page and its next-page link.
func ParseIndexEntries(body []byte, pageURL string) ([]IndexEntry, string, error) {
	doc, err := goquery.NewDocumentFromReader(bytes.NewReader(body))
	if err != nil {
		return nil, "", fmt.Errorf("portland: parse index: %w", err)
	}
	var out []IndexEntry
	doc.Find(".views-row .morsel").Each(func(_ int, m *goquery.Selection) {
		a := m.Find("h2 a").First()
		href := attr(a, "href")
		if href == "" || !strings.HasPrefix(href, "/council/documents/") {
			return
		}
		e := IndexEntry{
			URL:            Absolute(href),
			Heading:        text(a),
			Title:          firstNonEmpty(text(m.Find(".morsel__text strong").First()), text(a)),
			DocType:        docType(visibleText(m.Find(".badge").First()), Absolute(href)),
			DocumentNumber: text(m.Find(".field--name-field-document-number .field__item").First()),
		}
		m.Find(".field--label-inline").Each(func(_ int, f *goquery.Selection) {
			if text(f.Find(".field__label").First()) == "Disposition" {
				e.Disposition = text(f.Find(".field__item").First())
			}
		})
		for _, sel := range []string{
			".field--name-field-requested-council-date time",
			".field--name-field-date-of-final-disposition time",
			".view-display-id-entity_view_last_action time",
		} {
			if d := timeDate(m.Find(sel).First()); !d.IsZero() {
				e.Date = d
				break
			}
		}
		out = append(out, e)
	})

	next := ""
	if href := attr(doc.Find(`a[rel="next"]`).First(), "href"); href != "" {
		base, err := url.Parse(pageURL)
		if err == nil {
			if ref, err := url.Parse(href); err == nil {
				next = base.ResolveReference(ref).String()
			}
		}
	}
	return out, next, nil
}

// ParseIndex turns a listing page into links: documents inside the crawl
// window, and the next page while it can still contain such documents.
func ParseIndex(rec model.SourceRecord, body []byte, q source.DiscoverQuery) (*source.Result, error) {
	pageURL := firstNonEmpty(rec.FinalURL, rec.URL)
	entries, next, err := ParseIndexEntries(body, pageURL)
	if err != nil {
		return nil, err
	}
	res := &source.Result{}
	var oldest model.Date
	for _, e := range entries {
		res.Catalog = append(res.Catalog, catalogEntry(e, rec.ID))
		if e.Date.IsZero() {
			// Unscheduled items have no date yet; they are current, so include them.
			res.Links = append(res.Links, source.Link{URL: e.URL, Kind: source.KindDocument, Follow: true, Note: e.DocumentNumber})
			continue
		}
		if oldest.IsZero() || e.Date.Before(oldest) {
			oldest = e.Date
		}
		in := (q.Since.IsZero() || !e.Date.Before(q.Since)) && (q.Until.IsZero() || !q.Until.Before(e.Date))
		res.Links = append(res.Links, source.Link{URL: e.URL, Kind: source.KindDocument, Follow: in, Note: e.DocumentNumber})
	}
	if next != "" {
		follow := true
		if isPast(pageURL) && !q.Since.IsZero() && !oldest.IsZero() && oldest.Before(q.Since) {
			// The past listing is sorted newest first by date of final
			// disposition, so once a page reaches before the window, later
			// pages hold only older documents.
			follow = false
		}
		if len(entries) == 0 {
			follow = false
		}
		res.Links = append(res.Links, source.Link{URL: next, Kind: source.KindDocumentIndex, Follow: follow, Note: "next page"})
	}
	return res, nil
}

func isPast(pageURL string) bool {
	u, err := url.Parse(pageURL)
	return err == nil && strings.TrimSuffix(u.Path, "/") == "/council/documents/past"
}

var finalNumber = regexp.MustCompile(`^\d{5,7}$`)

// catalogEntry converts a listing row. A passed ordinance or adopted
// resolution is headed by its number, as on its own page.
func catalogEntry(e IndexEntry, recID model.ID) model.CatalogEntry {
	c := model.CatalogEntry{
		AdapterID:      AdapterID,
		URL:            e.URL,
		ExternalID:     e.DocumentNumber,
		DocType:        e.DocType,
		Title:          e.Title,
		Disposition:    e.Disposition,
		ListedDate:     e.Date,
		SourceRecordID: recID,
	}
	if finalNumber.MatchString(e.Heading) && e.Heading != e.DocumentNumber {
		c.Number = e.Heading
	}
	return c
}
