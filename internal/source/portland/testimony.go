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

var docNumberRe = regexp.MustCompile(`\d{4}-\d{3,4}`)

// ParseTestimony parses a document's written-testimony listing
// (<document-url>/testimony, paged with ?page=N).
//
// Each row has a single "Name" cell, a self-reported position and a comment
// that is cut off after a few lines with a "Read more" link to the full
// entry. The site does not separate a person's name from an organization, so
// the name is stored as given with an unknown submitter kind; the privacy
// policy therefore withholds it by default until it is classified.
func ParseTestimony(rec model.SourceRecord, body []byte) (*source.Result, error) {
	doc, err := goquery.NewDocumentFromReader(bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("portland: parse testimony: %w", err)
	}
	title := text(doc.Find("h1.page-title"))
	docNumber := docNumberRe.FindString(title)
	pageURL := firstNonEmpty(rec.FinalURL, rec.URL)
	canonical := firstNonEmpty(attr(doc.Find(`link[rel="canonical"]`), "href"), pageURL)
	docURL := strings.TrimSuffix(strings.SplitN(canonical, "?", 2)[0], "/testimony")
	if docNumber == "" && docURL == canonical {
		return nil, fmt.Errorf("portland: %s: cannot tell which document this testimony is for (title %q)", rec.URL, title)
	}
	res := &source.Result{}
	batch := source.TestimonyBatch{DocumentExternalID: docNumber, DocumentURL: docURL, Items: []model.Testimony{}}

	doc.Find("table tbody tr").Each(func(_ int, tr *goquery.Selection) {
		cells := tr.Children()
		if cells.Length() < 3 {
			return
		}
		t := model.Testimony{
			SubmitterName:  text(cells.Eq(0)),
			PositionRaw:    text(cells.Eq(1)),
			Channel:        "written",
			SourceRecordID: rec.ID,
		}
		t.Position = normalizePosition(t.PositionRaw)
		comment := cells.Eq(2)
		if more := comment.Find("a.views-more-link, a:contains('Read more')").First(); more.Length() > 0 {
			href := attr(more, "href")
			t.ExternalID = lastPathSegment(href)
			res.Links = append(res.Links, source.Link{URL: Absolute(href), Kind: KindTestimonyItem, Note: docNumber})
		}
		var attachments []string
		comment.Find("a.document--download").Each(func(_ int, a *goquery.Selection) {
			attachments = append(attachments, "Attachment: "+firstNonEmpty(visibleText(a), "file")+" "+Absolute(attr(a, "href")))
		})
		c := comment.Clone()
		c.Find(".item-list, a.views-more-link").Remove()
		c.Find("a").Each(func(_ int, a *goquery.Selection) {
			if strings.EqualFold(text(a), "Read more") {
				a.Remove()
			}
		})
		t.Comment = strings.Join(append(nonEmpty(multiline(c)), attachments...), "\n")
		batch.Items = append(batch.Items, t)
	})
	res.Testimony = append(res.Testimony, batch)

	if href := attr(doc.Find(`a[rel="next"]`).First(), "href"); href != "" {
		if base, err := url.Parse(pageURL); err == nil {
			if ref, err := url.Parse(href); err == nil {
				res.Links = append(res.Links, source.Link{URL: base.ResolveReference(ref).String(), Kind: source.KindTestimony, Follow: true, Note: docNumber + " next page"})
			}
		}
	}
	return res, nil
}

// KindTestimonyItem is a single testimony entry page (full comment). It is
// recorded as a link but not fetched by default.
const KindTestimonyItem source.PageKind = "testimony_item"

func normalizePosition(raw string) model.Position {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "":
		return model.PositionUnstated
	case "support":
		return model.PositionSupport
	case "oppose":
		return model.PositionOppose
	case "support with changes":
		return model.PositionSupportWithChanges
	case "neutral":
		return model.PositionNeutral
	}
	return model.PositionOther
}

// multiline returns the selection's text with line breaks preserved and
// whitespace inside lines collapsed.
func multiline(s *goquery.Selection) []string {
	h, _ := s.Html()
	h = regexp.MustCompile(`(?i)<br\s*/?>|</p>|</li>`).ReplaceAllString(h, "\n")
	frag, err := goquery.NewDocumentFromReader(strings.NewReader("<div>" + h + "</div>"))
	if err != nil {
		return nil
	}
	return strings.Split(frag.Text(), "\n")
}

func nonEmpty(lines []string) []string {
	var out []string
	for _, l := range lines {
		if l = clean(l); l != "" {
			out = append(out, l)
		}
	}
	return out
}

func lastPathSegment(href string) string {
	u, err := url.Parse(href)
	if err != nil {
		return ""
	}
	p := strings.TrimSuffix(u.Path, "/")
	return p[strings.LastIndex(p, "/")+1:]
}
