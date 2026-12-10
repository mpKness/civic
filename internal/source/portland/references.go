package portland

import (
	"net/url"
	"regexp"
	"strings"

	"github.com/PuerkitoBio/goquery"

	"github.com/mpKness/civic/internal/model"
)

// Reference kinds found on Portland pages.
const (
	RefOrdinance  = "ordinance"
	RefResolution = "resolution"
	RefDocument   = "document" // a council document number such as 2026-311
	RefCode       = "code"     // a City Code title, chapter or section
)

const numList = `(?:\s*(?:,|and|,\s*and)\s*(?:No\.?\s*)?%s)*`

var (
	ordinanceRef  = regexp.MustCompile(`(?i)\bOrdinances?\s+(?:Nos?\.?\s*|Numbers?\s*)?(\d{6}` + strings.ReplaceAll(numList, "%s", `\d{6}`) + `)\b`)
	resolutionRef = regexp.MustCompile(`(?i)\bResolutions?\s+(?:Nos?\.?\s*|Numbers?\s*)?(\d{5}` + strings.ReplaceAll(numList, "%s", `\d{5}`) + `)\b`)
	// 2026-311, but not year ranges (2026-2029) or fiscal years (FY 2026-27 is too short anyway).
	documentRef   = regexp.MustCompile(`\b(20[1-3]\d-\d{3,4})\b`)
	yearRange     = regexp.MustCompile(`^20\d\d-20\d\d$`)
	codeRef       = regexp.MustCompile(`(?i)\b(Titles?|Chapters?|Sections?)\s+(\d+(?:\.\d+)*(?:\s*(?:,|and|,\s*and)\s*\d+(?:\.\d+)*)*)`)
	digitsRun     = regexp.MustCompile(`\d+(?:\.\d+)*`)
	archiveNumber = regexp.MustCompile(`(?i)^(?:(ordinance|resolution)\s+(?:No\.?\s*)?)?(\d{5,6})$`)
	refLinkPath   = regexp.MustCompile(`^/council/documents/([a-z_-]+)/(?:[a-z_-]+/)?(\d{5,6}|20\d\d-\d{3,4})/?$`)
)

// extractReferences finds mentions of other records in a document page:
// ordinance, resolution and document numbers and City Code chapters in the
// text, and links to other council documents or the eFiles archive. self
// holds the document's own numbers, which are skipped.
func extractReferences(article *goquery.Selection, self map[string]bool, recID model.ID) []model.Reference {
	body := article.Clone()
	body.Find(".visually-hidden, .field--name-field-documents-and-exhibits, .field--name-field-amendments, script, style").Remove()
	// The history table repeats the document's own number and links to
	// meeting media; it holds no references.
	body.Find("h2").FilterFunction(func(_ int, h *goquery.Selection) bool {
		return text(h) == "Document history"
	}).Closest(".view").Remove()
	var parts []string
	body.Find("p, li, td, h2, h3, h4, .field__item").Each(func(_ int, s *goquery.Selection) {
		if s.Find("p, li, td, .field__item").Length() == 0 {
			if t := text(s); t != "" {
				parts = append(parts, t)
			}
		}
	})
	txt := strings.Join(parts, "\n")

	var out []model.Reference
	seen := map[string]bool{}
	add := func(kind, value, context string) {
		if value == "" || self[value] || seen[kind+" "+value] {
			return
		}
		seen[kind+" "+value] = true
		out = append(out, model.Reference{Kind: kind, Value: value, Context: context, SourceRecordID: recID})
	}
	for _, m := range ordinanceRef.FindAllStringSubmatchIndex(txt, -1) {
		for _, n := range digitsRun.FindAllString(txt[m[2]:m[3]], -1) {
			add(RefOrdinance, n, sentence(txt, m[0], m[1]))
		}
	}
	for _, m := range resolutionRef.FindAllStringSubmatchIndex(txt, -1) {
		for _, n := range digitsRun.FindAllString(txt[m[2]:m[3]], -1) {
			add(RefResolution, n, sentence(txt, m[0], m[1]))
		}
	}
	for _, m := range documentRef.FindAllStringSubmatchIndex(txt, -1) {
		v := txt[m[2]:m[3]]
		if yearRange.MatchString(v) || strings.HasSuffix(strings.TrimSpace(txt[max(0, m[0]-3):m[0]]), "FY") {
			continue
		}
		add(RefDocument, v, sentence(txt, m[0], m[1]))
	}
	for _, m := range codeRef.FindAllStringSubmatchIndex(txt, -1) {
		word := strings.ToLower(strings.TrimSuffix(strings.ToLower(txt[m[2]:m[3]]), "s"))
		nums := digitsRun.FindAllString(txt[m[4]:m[5]], -1)
		// "Section 1." in an ordinance's own text is not a code section; a
		// code reference either names the Code nearby or has a dotted number.
		nearCode := strings.Contains(strings.ToLower(txt[max(0, m[0]-30):m[0]]), "code")
		for _, n := range nums {
			if !nearCode && !strings.Contains(n, ".") {
				continue
			}
			if word == "title" && strings.Contains(n, ".") {
				continue
			}
			add(RefCode, word+" "+n, sentence(txt, m[0], m[1]))
		}
	}

	// Links, with the link text as context.
	body.Find("a[href]").Each(func(_ int, a *goquery.Selection) {
		href := attr(a, "href")
		u, err := url.Parse(Absolute(href))
		if err != nil {
			return
		}
		switch {
		case strings.HasSuffix(u.Host, "efiles.portlandoregon.gov"):
			// Archive links to older ordinances and resolutions usually carry
			// the number as their text; links to media ("Presentation") don't.
			t := text(a)
			if m := archiveNumber.FindStringSubmatch(t); m != nil {
				kind := RefResolution
				if strings.EqualFold(m[1], "ordinance") || (m[1] == "" && len(m[2]) == 6) {
					kind = RefOrdinance
				}
				add(kind, m[2], firstNonEmpty(linkContext(a), t)+" ("+u.String()+")")
			}
		case u.Host == "www.portland.gov":
			m := refLinkPath.FindStringSubmatch(u.Path)
			if m == nil {
				return
			}
			kind := RefDocument
			switch {
			case strings.Contains(m[1], "ordinance") && len(m[2]) == 6:
				kind = RefOrdinance
			case m[1] == "resolution" && len(m[2]) == 5:
				kind = RefResolution
			}
			add(kind, m[2], linkContext(a))
		}
	})
	return out
}

// sentence returns the sentence around txt[start:end], at most about 300
// characters, as evidence for a reference.
func sentence(txt string, start, end int) string {
	const span = 150
	lo := max(0, start-span)
	if i := lastSentenceBreak(txt[lo:start]); i >= 0 {
		lo += i
	} else if lo > 0 {
		if j := strings.IndexByte(txt[lo:start], ' '); j >= 0 {
			lo += j + 1
		}
	}
	hi := min(len(txt), end+span)
	if i := firstSentenceBreak(txt[end:hi]); i >= 0 {
		hi = end + i + 1
	} else if hi < len(txt) {
		if j := strings.LastIndexByte(txt[end:hi], ' '); j >= 0 {
			hi = end + j
		}
	}
	s := strings.TrimSpace(txt[lo:hi])
	if lo > 0 && !strings.HasSuffix(strings.TrimSpace(txt[:lo]), ".") && !strings.HasSuffix(txt[:lo], "\n") {
		s = "…" + s
	}
	if hi < len(txt) && !strings.HasSuffix(s, ".") {
		s += "…"
	}
	return strings.ReplaceAll(s, "\n", " ")
}

func lastSentenceBreak(s string) int {
	best := -1
	for _, sep := range []string{". ", "\n"} {
		if i := strings.LastIndex(s, sep); i >= 0 && i+len(sep) > best {
			best = i + len(sep)
		}
	}
	return best
}

func firstSentenceBreak(s string) int {
	best := -1
	for _, sep := range []string{". ", ".\n", "\n"} {
		if i := strings.Index(s, sep); i >= 0 && (best < 0 || i < best) {
			best = i
		}
	}
	if best < 0 && strings.HasSuffix(s, ".") {
		best = len(s) - 1
	}
	return best
}

func linkContext(a *goquery.Selection) string {
	t := text(a)
	if p := a.Closest("p, li"); p.Length() > 0 {
		if pt := text(p); len(pt) <= 300 {
			return pt
		}
	}
	return t
}
