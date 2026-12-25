package portland

import (
	"bytes"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/PuerkitoBio/goquery"

	"github.com/mpKness/civic/internal/model"
	"github.com/mpKness/civic/internal/source"
)

// ParseDocument parses a council document page.
func ParseDocument(rec model.SourceRecord, body []byte) (*model.DocumentGraph, []source.Link, error) {
	doc, err := goquery.NewDocumentFromReader(bytes.NewReader(body))
	if err != nil {
		return nil, nil, fmt.Errorf("portland: parse html: %w", err)
	}
	article := doc.Find("#block-cloudy-content article").First()
	if article.Length() == 0 {
		return nil, nil, fmt.Errorf("portland: %s: no document article found (page layout changed?)", rec.URL)
	}

	g := &model.DocumentGraph{}
	d := &g.Document
	d.AdapterID = AdapterID
	d.SourceRecordID = rec.ID

	d.CanonicalURL = attr(doc.Find(`link[rel="canonical"]`), "href")
	if d.CanonicalURL == "" {
		d.CanonicalURL = firstNonEmpty(rec.FinalURL, rec.URL)
	}

	pageTitle := text(doc.Find("h1.page-title"))
	d.DocType = docType(visibleText(article.Find(".badge").First()), d.CanonicalURL)
	d.Title = text(article.Find(".field--name-field-full-document-title"))
	d.ShortTitle = pageTitle
	if d.Title == "" {
		d.Title = pageTitle
	}
	d.StatusRaw = text(article.Find(".field--name-field-council-document-status .field__item"))
	d.Status = normalizeStatus(d.StatusRaw)
	d.AmendedByBody = text(article.Find(".field--name-field-amended-by-council .field__item")) != ""
	d.IntroducedByText = joinItems(doc.Find(".field--name-field-introduced-by .field__item"))
	d.Department = joinItems(doc.Find(".field--name-field-bureau .field__item"))
	d.EffectiveDate = timeDate(doc.Find(".field--name-field-effective-date time").First())
	d.Summary = summarize(text(doc.Find(".field--name-field-purpose-and-background .field__item").First()))

	docNumber := text(doc.Find(".field--name-field-document-number .field__item").First())
	if docNumber == "" {
		docNumber = strings.TrimSpace(strings.TrimPrefix(text(doc.Find("h2:contains('Document history')").Parent().Find("header p")), "Document number:"))
	}
	if docNumber != "" {
		g.Identifiers = append(g.Identifiers, model.DocumentIdentifier{Scheme: "document_number", Value: docNumber})
	}
	// A passed ordinance or resolution is titled with its number.
	if regexp.MustCompile(`^\d{5,7}$`).MatchString(pageTitle) && pageTitle != docNumber && d.DocType != "" {
		g.Identifiers = append(g.Identifiers, model.DocumentIdentifier{Scheme: d.DocType + "_number", Value: pageTitle})
		d.ShortTitle = ""
	}
	if pageTitle == docNumber || pageTitle == d.Title {
		d.ShortTitle = ""
	}
	d.ExternalID = docNumber
	if d.ExternalID == "" {
		// Older pages may lack a document number; fall back to the path.
		if u, err := url.Parse(d.CanonicalURL); err == nil {
			d.ExternalID = u.Path
		}
	}

	// Signature block: "Passed as amended by Council <time>".
	article.Find("p").Each(func(_ int, p *goquery.Selection) {
		if d.FinalActionDate.IsZero() && p.Find("time").Length() > 0 && strings.Contains(text(p), "by Council") {
			d.FinalActionDate = timeDate(p.Find("time").First())
		}
	})

	var links []source.Link
	g.Files, links = parseFiles(doc.Find(".field--name-field-documents-and-exhibits .field__item"), rec.ID)
	g.Amendments = parseAmendments(doc.Find(".field--name-field-amendments .field__item"), rec.ID)
	for _, a := range g.Amendments {
		if a.FileURL != "" {
			links = append(links, source.Link{URL: a.FileURL, Kind: source.KindFile, Note: a.Label})
		}
	}

	history := doc.Find("h2").FilterFunction(func(_ int, s *goquery.Selection) bool {
		return text(s) == "Document history"
	}).First().Closest(".view")
	history.Find("table tbody tr").Each(func(i int, tr *goquery.Selection) {
		eg := parseHistoryRow(tr, rec.ID)
		eg.Event.Seq = i + 1
		g.Events = append(g.Events, eg)
		if eg.Meeting != nil && eg.Meeting.AgendaURL != "" {
			links = append(links, source.Link{URL: eg.Meeting.AgendaURL, Kind: source.KindAgenda})
		}
	})
	if d.FinalActionDate.IsZero() && isFinal(d.Status) && len(g.Events) > 0 {
		d.FinalActionDate = g.Events[len(g.Events)-1].Event.OccurredOn
	}

	self := map[string]bool{d.ExternalID: true}
	for _, x := range g.Identifiers {
		self[x.Value] = true
	}
	g.References = extractReferences(article, self, rec.ID)
	// Public communications list members of the public who signed up to
	// speak, and appointments carry appointees' bios and home
	// neighborhoods: neither page's text is searchable or placed on the
	// map, only its title.
	if !skipPlaces(d.DocType, d.Title) {
		g.Text = placeText(article)
		g.Places = extractPlaces(d.Title, g.Text, rec.ID)
	}

	links = append(links, source.Link{URL: strings.TrimSuffix(d.CanonicalURL, "/") + "/testimony", Kind: source.KindTestimony, Follow: true, Note: docNumber})
	return g, links, nil
}

func isFinal(s model.DocumentStatus) bool {
	switch s {
	case model.StatusPassed, model.StatusFailed, model.StatusWithdrawn, model.StatusPlacedFile:
		return true
	}
	return false
}

// docType derives a lowercase type ("ordinance", "emergency_ordinance").
func docType(badge, canonical string) string {
	t := strings.ToLower(strings.TrimSpace(badge))
	if t == "" {
		if u, err := url.Parse(canonical); err == nil {
			parts := strings.Split(strings.Trim(u.Path, "/"), "/")
			if len(parts) >= 3 {
				t = parts[2]
			}
		}
	}
	t = strings.NewReplacer(" ", "_", "-", "_").Replace(t)
	return t
}

func normalizeStatus(raw string) model.DocumentStatus {
	s := strings.ToLower(raw)
	switch {
	case s == "":
		return model.StatusUnknown
	case strings.HasPrefix(s, "passed"), strings.HasPrefix(s, "adopted"), strings.HasPrefix(s, "accepted"),
		strings.HasPrefix(s, "approved"), strings.HasPrefix(s, "confirmed"):
		return model.StatusPassed
	case strings.HasPrefix(s, "failed"), strings.HasPrefix(s, "rejected"), strings.HasPrefix(s, "not adopted"):
		return model.StatusFailed
	case strings.HasPrefix(s, "withdrawn"):
		return model.StatusWithdrawn
	case strings.HasPrefix(s, "placed on file"):
		return model.StatusPlacedFile
	case strings.HasPrefix(s, "referred"):
		return model.StatusReferred
	case strings.Contains(s, "introduced"), strings.Contains(s, "scheduled"), strings.Contains(s, "pending"),
		strings.Contains(s, "continued"), strings.Contains(s, "second reading"), strings.Contains(s, "agenda"):
		return model.StatusPending
	}
	return model.StatusUnknown
}

var sizeSuffix = regexp.MustCompile(`^\d+(\.\d+)?\s*(bytes|KB|MB|GB)$`)

func parseFiles(items *goquery.Selection, recID model.ID) ([]model.DocumentFile, []source.Link) {
	var files []model.DocumentFile
	var links []source.Link
	items.Each(func(_ int, it *goquery.Selection) {
		a := it.Find("a").First()
		href := attr(a, "href")
		if href == "" {
			return
		}
		f := model.DocumentFile{
			Label:          text(a),
			URL:            Absolute(href),
			SourceRecordID: recID,
		}
		it.Find("span").Each(func(_ int, s *goquery.Selection) {
			if t := text(s); sizeSuffix.MatchString(t) {
				f.SizeText = t
			}
		})
		f.Kind = fileKind(f.Label)
		files = append(files, f)
		links = append(links, source.Link{URL: f.URL, Kind: source.KindFile, Note: f.Label})
	})
	return files, links
}

func fileKind(label string) model.FileKind {
	l := strings.ToLower(label)
	switch {
	case strings.HasPrefix(l, "testimony list"):
		return model.FileTestimonyList
	case strings.Contains(l, "testimony"):
		return model.FileWrittenTestimony
	case strings.HasPrefix(l, "exhibit"), strings.HasPrefix(l, "attachment"):
		return model.FileExhibit
	case strings.HasPrefix(l, "presentation"):
		return model.FilePresentation
	case strings.HasPrefix(l, "supplemental"):
		return model.FileSupplemental
	case strings.Contains(l, "impact statement"):
		return model.FileImpactStatement
	case strings.HasPrefix(l, "ordinance"), strings.HasPrefix(l, "resolution"), strings.HasPrefix(l, "emergency ordinance"):
		return model.FileText
	case strings.Contains(l, "amendment"):
		return model.FileAmendment
	}
	return model.FileOther
}

// "Approved amendment - Kanal 2 (October 7, 2026)"
var amendmentLabel = regexp.MustCompile(`^(?i)((?:[a-z ]+ )?amendment)\s+[-–—]\s+(.+?)(?:\s+\(([A-Z][a-z]+ \d{1,2}, \d{4})\))?$`)

func parseAmendments(items *goquery.Selection, recID model.ID) []model.Amendment {
	var out []model.Amendment
	items.Each(func(_ int, it *goquery.Selection) {
		a := it.Find("a").First()
		title := text(a)
		if title == "" {
			return
		}
		am := model.Amendment{TitleRaw: title, FileURL: Absolute(attr(a, "href")), SourceRecordID: recID, Label: title}
		if m := amendmentLabel.FindStringSubmatch(title); m != nil {
			am.StatusRaw = m[1]
			am.Label = m[2]
			am.Status = amendmentStatus(m[1])
			if m[3] != "" {
				if t, err := time.Parse("January 2, 2006", m[3]); err == nil {
					am.OfferedOn = model.DateOf(t)
				}
			}
		}
		out = append(out, am)
	})
	return out
}

func amendmentStatus(raw string) string {
	s := strings.ToLower(strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(strings.ToLower(raw)), "amendment")))
	switch s {
	case "approved", "adopted", "passed":
		return "approved"
	case "failed", "rejected":
		return "failed"
	case "withdrawn":
		return "withdrawn"
	case "":
		return ""
	}
	return strings.ReplaceAll(s, " ", "_") // e.g. "approved_and_failed"
}

// --- small goquery helpers ---

var spaces = regexp.MustCompile(`\s+`)

// clean collapses whitespace (including non-breaking spaces) and trims.
func clean(s string) string {
	s = strings.ReplaceAll(s, " ", " ")
	return strings.TrimSpace(spaces.ReplaceAllString(s, " "))
}

func text(s *goquery.Selection) string { return clean(s.Text()) }

// visibleText is text without screen-reader-only labels such as "Label:".
func visibleText(s *goquery.Selection) string {
	c := s.Clone()
	c.Find(".visually-hidden").Remove()
	return text(c)
}

func attr(s *goquery.Selection, name string) string {
	v, _ := s.Attr(name)
	return strings.TrimSpace(v)
}

func joinItems(s *goquery.Selection) string {
	var parts []string
	s.Each(func(_ int, it *goquery.Selection) {
		if t := text(it); t != "" {
			parts = append(parts, t)
		}
	})
	return strings.Join(parts, "; ")
}

func timeDate(s *goquery.Selection) model.Date {
	v := attr(s, "datetime")
	if len(v) >= 10 {
		if d, err := model.ParseDate(v[:10]); err == nil {
			return d
		}
	}
	return model.Date{}
}

// summaryMax caps the "what it does" line. Purpose statements run from one
// sentence to several paragraphs; the first sentence or two says what the
// document does.
const summaryMax = 320

// summarize keeps the leading sentences of a purpose statement that fit in
// summaryMax characters, and always at least the first sentence (cut at a
// word boundary if that alone is too long).
func summarize(s string) string {
	s = clean(s)
	if s == "" {
		return ""
	}
	var out string
	rest := s
	for rest != "" {
		i := sentenceEnd(rest)
		next := strings.TrimSpace(rest[:i])
		if out != "" && len(out)+1+len(next) > summaryMax {
			break
		}
		if out == "" {
			out = next
		} else {
			out += " " + next
		}
		rest = strings.TrimSpace(rest[i:])
		if len(out) >= summaryMax/2 {
			break
		}
	}
	if len(out) > summaryMax {
		cut := strings.LastIndex(out[:summaryMax], " ")
		if cut < summaryMax/2 {
			cut = summaryMax
		}
		out = strings.TrimRight(out[:cut], ",;: ") + "…"
	}
	return out
}

// sentenceEnd returns the index just past the first sentence in s: a ".",
// "!" or "?" followed by a space and a capital letter or digit, or the end.
// Abbreviations such as "St." or "No." followed by a capitalized word can
// end a sentence early; that only makes the summary shorter.
func sentenceEnd(s string) int {
	for i := 0; i < len(s)-2; i++ {
		switch s[i] {
		case '.', '!', '?':
			if s[i+1] == ' ' {
				c := s[i+2]
				if (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') {
					return i + 1
				}
			}
		}
	}
	return len(s)
}
