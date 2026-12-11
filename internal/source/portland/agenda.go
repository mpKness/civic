package portland

import (
	"bytes"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/PuerkitoBio/goquery"

	"github.com/mpKness/civic/internal/model"
	"github.com/mpKness/civic/internal/source"
)

// Agendas live under /council/agenda:
//
//	/council/agenda                      the council's current agenda, links to committee pages
//	/council/agenda/{committee}          a committee's current agenda and its recent ones
//	/council/agenda/all?committee=N      every agenda of one body, newest first, paged
//	/council/agenda[/{committee}]/Y/M/D  one agenda: its sessions and items in order
//
// The council publishes an agenda by 9:00 am the Friday before the meeting,
// so the current agenda is usually an upcoming one.
const AgendaHomeURL = BaseURL + "/council/agenda"

var (
	agendaPath      = regexp.MustCompile(`^/council/agenda(?:/([a-z0-9-]+))?/(\d{4})/(\d{1,2})/(\d{1,2})$`)
	agendaIndexPath = regexp.MustCompile(`^/council/agenda(?:/all|/[a-z0-9-]*committee[a-z0-9-]*)?$`)
	agendaTitle     = regexp.MustCompile(`^.*?\d{4},?\s+(.+)$`)
	// A note after the body name: "(Cancelled)", "(Special Meeting)",
	// " - CANCELLED".
	agendaTitleNote = regexp.MustCompile(`(?:\s*\(([^()]*)\)|\s+[-–—]\s+([^-–—]+))$`)
	agendaWord      = regexp.MustCompile(`(?i)(?:^|\s+)agenda$`)
	cancelledWord   = regexp.MustCompile(`(?i)\bcancell?ed\b`)
)

// classifyAgenda reports the kind of a path under /council/agenda.
func classifyAgenda(p string) (source.PageKind, bool) {
	switch {
	case agendaPath.MatchString(p):
		return source.KindAgenda, true
	case agendaIndexPath.MatchString(p):
		return source.KindAgendaIndex, true
	}
	return "", false
}

// AgendaDate returns the date in an agenda URL: the first day it covers.
func AgendaDate(rawURL string) (model.Date, bool) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return model.Date{}, false
	}
	m := agendaPath.FindStringSubmatch(strings.TrimSuffix(u.Path, "/"))
	if m == nil {
		return model.Date{}, false
	}
	y, _ := strconv.Atoi(m[2])
	mo, _ := strconv.Atoi(m[3])
	d, _ := strconv.Atoi(m[4])
	t := time.Date(y, time.Month(mo), d, 0, 0, 0, 0, time.UTC)
	if t.Month() != time.Month(mo) {
		return model.Date{}, false
	}
	return model.DateOf(t), true
}

// wantAgenda reports whether a crawl in window q should fetch the agenda
// dated d. Upcoming agendas are always wanted when the window reaches the
// present, since they are what people check before a meeting.
func wantAgenda(d model.Date, q source.DiscoverQuery) bool {
	inWindow := (q.Since.IsZero() || !d.Before(q.Since)) && (q.Until.IsZero() || !q.Until.Before(d))
	if inWindow || q.Now.IsZero() {
		return inWindow
	}
	today := model.DateOf(q.Now.In(pacific()))
	return !d.Before(today) && (q.Until.IsZero() || !q.Until.Before(today))
}

// pacific is Portland's time zone, falling back to a fixed offset when the
// system has no zone database (the container image has none). Only the
// date matters here, so the hour of error around DST changes is harmless.
func pacific() *time.Location {
	if loc, err := time.LoadLocation("America/Los_Angeles"); err == nil {
		return loc
	}
	return time.FixedZone("PT", -8*3600)
}

// ParseAgendaIndex turns a list of agendas into links: agendas in the crawl
// window or upcoming, other bodies' agenda pages, and the body's full list
// (and its next page) while it can still reach into the window.
func ParseAgendaIndex(rec model.SourceRecord, body []byte, q source.DiscoverQuery) (*source.Result, error) {
	pageURL := firstNonEmpty(rec.FinalURL, rec.URL)
	doc, err := goquery.NewDocumentFromReader(bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("portland: parse agenda list: %w", err)
	}
	base, err := url.Parse(pageURL)
	if err != nil {
		return nil, err
	}
	main := doc.Find("main").First()
	if main.Length() == 0 {
		main = doc.Selection
	}
	res := &source.Result{}
	seen := map[string]bool{}
	var oldest model.Date
	var lists []string
	main.Find("a[href]").Each(func(_ int, a *goquery.Selection) {
		ref, err := url.Parse(attr(a, "href"))
		if err != nil {
			return
		}
		u := base.ResolveReference(ref)
		if u.Host != Host && u.Host != "portland.gov" {
			return
		}
		u.Fragment = ""
		p := strings.TrimSuffix(u.Path, "/")
		abs := u.String()
		if seen[abs] {
			return
		}
		switch {
		case agendaPath.MatchString(p):
			seen[abs] = true
			d, _ := AgendaDate(abs)
			if oldest.IsZero() || d.Before(oldest) {
				oldest = d
			}
			res.Links = append(res.Links, source.Link{URL: abs, Kind: source.KindAgenda, Follow: wantAgenda(d, q), Note: d.String()})
		case p == "/council/agenda/all" && u.Query().Get("committee") != "":
			seen[abs] = true
			lists = append(lists, abs)
		case agendaIndexPath.MatchString(p) && p != "/council/agenda/all" && p != "/council/agenda":
			// Another body's agenda page; each shows that body's upcoming agenda.
			seen[abs] = true
			res.Links = append(res.Links, source.Link{URL: abs, Kind: source.KindAgendaIndex, Follow: true, Note: "agendas"})
		}
	})
	// The landing pages show only recent agendas; the full list (and its
	// later pages, newest first) is needed only while the window starts
	// before the oldest agenda seen so far.
	reachesBack := q.Since.IsZero() || oldest.IsZero() || !oldest.Before(q.Since)
	if strings.TrimSuffix(base.Path, "/") == "/council/agenda/all" {
		if next := attr(doc.Find(`a[rel="next"]`).First(), "href"); next != "" {
			if ref, err := url.Parse(next); err == nil {
				u := base.ResolveReference(ref)
				// Drupal's pager keeps the filter in the query string.
				if u.Query().Get("committee") == "" && base.Query().Get("committee") != "" {
					v := u.Query()
					v.Set("committee", base.Query().Get("committee"))
					u.RawQuery = v.Encode()
				}
				res.Links = append(res.Links, source.Link{URL: u.String(), Kind: source.KindAgendaIndex,
					Follow: reachesBack && !oldest.IsZero(), Note: "next page"})
			}
		}
	} else {
		for _, l := range lists {
			res.Links = append(res.Links, source.Link{URL: l, Kind: source.KindAgendaIndex, Follow: reachesBack, Note: "all agendas"})
		}
	}
	return res, nil
}

// ParseAgenda parses one agenda page: its body, each session's date and
// time, and each item in order with the document it takes up.
func ParseAgenda(rec model.SourceRecord, body []byte, q source.DiscoverQuery) (*source.Result, error) {
	pageURL := firstNonEmpty(rec.FinalURL, rec.URL)
	if u, err := url.Parse(pageURL); err == nil {
		u.Fragment, u.RawQuery = "", ""
		pageURL = u.String()
	}
	doc, err := goquery.NewDocumentFromReader(bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("portland: parse agenda: %w", err)
	}
	bodyName, cancelled := agendaBody(text(doc.Find("h1.page-title").First()))
	g := model.AgendaGraph{URL: pageURL, BodyName: bodyName}
	if g.BodyName == "" {
		return nil, fmt.Errorf("portland: agenda %s: no title naming the body", pageURL)
	}
	res := &source.Result{}
	urlDate, _ := AgendaDate(pageURL)
	follow := wantAgenda(urlDate, q)
	seq := 0
	doc.Find(".relation--type-council-session").Each(func(_ int, s *goquery.Selection) {
		var sess model.AgendaSession
		sess.Meeting = model.Meeting{AgendaURL: pageURL, ExternalID: attr(s, "id"), SourceRecordID: rec.ID}
		t := s.Find(".session-meta time").First()
		sess.Meeting.Date, sess.Meeting.StartsAt = sessionTime(t)
		if sess.Meeting.Date.IsZero() {
			sess.Meeting.Date = urlDate
		}
		sess.Status = text(s.Find(".field--name-field-session-status .field__item").First())
		if sess.Status == "" && cancelled {
			// A cancelled meeting's sessions carry no status; only the
			// title says so. Without one it would show as upcoming.
			sess.Status = "Cancelled"
		}
		section := ""
		s.Find("h3, .relation--type-agenda-item").Each(func(_ int, n *goquery.Selection) {
			if goquery.NodeName(n) == "h3" {
				section = text(n)
				return
			}
			seq++
			it := parseAgendaItem(n)
			it.AgendaURL, it.Seq, it.Section, it.SourceRecordID = pageURL, seq, section, rec.ID
			sess.Items = append(sess.Items, it)
			if it.DocumentURL != "" {
				res.Links = append(res.Links, source.Link{URL: it.DocumentURL, Kind: source.KindDocument, Follow: follow, Note: it.DocumentNumber})
			}
		})
		g.Sessions = append(g.Sessions, sess)
	})
	res.Agendas = []model.AgendaGraph{g}
	return res, nil
}

func parseAgendaItem(n *goquery.Selection) model.AgendaItem {
	it := model.AgendaItem{
		ExternalID:     attr(n, "id"),
		Number:         text(n.ChildrenFiltered("h4").First()),
		DocumentNumber: text(n.Find(".field--name-field-document-number .field__item").First()),
		TimeRequested:  text(n.Find(".field--name-field-time-requested .field__item").First()),
		Note:           text(n.Find(".field--name-field-agenda-item-note .field__item").First()),
	}
	disp := n.Find(".field--name-field-agenda-item-disposition").First().Clone()
	disp.Find(".field__label").Remove()
	it.Disposition = text(disp)

	head := n.Find(".council-document__title").First()
	if a := head.Find("a").First(); a.Length() > 0 {
		it.DocumentURL = Absolute(attr(a, "href"))
		it.Title = text(a)
		rest := head.Clone()
		rest.Find("a").Remove()
		badge := strings.Trim(text(rest), "() ")
		it.DocType = docType(badge, it.DocumentURL)
	}
	if it.Title == "" {
		// Items without a document (an update, a pre-gavel note) are
		// described by their note alone.
		it.Title, it.Note = it.Note, ""
	}
	return it
}

// agendaBody turns "December 9-10, 2026 Council agenda" into "City Council"
// and "December 8, 2026 Public Works Committee agenda" into "Public Works
// Committee", matching the body names on document pages. Titles vary: a
// comma after the year, "Agenda" capitalized, no "agenda" at all (some
// Committee of the Whole agendas), or a trailing note such as
// "(Special Meeting)", "(Cancelled)" or " - CANCELLED". It reports whether
// a note says the meeting was cancelled.
func agendaBody(title string) (name string, cancelled bool) {
	m := agendaTitle.FindStringSubmatch(strings.TrimSpace(title))
	if m == nil {
		return "", false
	}
	name = m[1]
	for {
		n := agendaTitleNote.FindStringSubmatchIndex(name)
		if n == nil {
			break
		}
		if cancelledWord.MatchString(name[n[0]:]) {
			cancelled = true
		}
		name = name[:n[0]]
	}
	name = strings.TrimSpace(agendaWord.ReplaceAllString(name, ""))
	if strings.EqualFold(name, "Council") {
		return CouncilName, cancelled
	}
	return name, cancelled
}

// sessionTime reads a session's <time>. Its text is Portland local time
// ("Wednesday, December 9, 2026 9:30 am"), which gives the meeting's
// calendar date; its datetime attribute is the instant in UTC.
func sessionTime(t *goquery.Selection) (model.Date, time.Time) {
	var at time.Time
	if v := attr(t, "datetime"); v != "" {
		at, _ = time.Parse(time.RFC3339, v)
	}
	if lt, err := time.Parse("Monday, January 2, 2006 3:04 pm", text(t)); err == nil {
		return model.DateOf(lt), at
	}
	if !at.IsZero() {
		return model.DateOf(at.In(pacific())), at
	}
	return model.Date{}, at
}
