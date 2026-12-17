// Package metro is the source adapter for the Metro Council, the Portland
// area's regional government, read from Metro's public Legistar Web API
// (webapi.legistar.com/v1/oregonmetro).
//
// The API spreads what Portland shows on one page over several responses: a
// matter (document), its history, its attachments, its sponsors and a vote
// list per action. The adapter implements source.Bundler so the ingester
// fetches those parts through its polite, recorded client and the adapter
// parses them together, offline. It never performs HTTP itself.
package metro

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/mpKness/civic/internal/model"
	"github.com/mpKness/civic/internal/source"
)

// AdapterID is the stable ID of this adapter.
const AdapterID = "metro-council"

// Host is the API host.
const Host = "webapi.legistar.com"

// Client is Metro's Legistar client name.
const Client = "oregonmetro"

// APIBase is the root of every API URL.
const APIBase = "https://" + Host + "/v1/" + Client

// InSite is Metro's public Legistar site, for links people can open.
const InSite = "https://oregonmetro.legistar.com"

// Legistar body IDs this adapter follows.
const (
	bodyCouncil     = 138 // "Council meeting": votes happen here
	bodyWorkSession = 185 // "Council work session": no votes, but on the calendar
)

// CouncilName is the body civic stores for the council.
const CouncilName = "Metro Council"

// pageSize is Legistar's maximum page; a full page means there may be more.
const pageSize = 1000

// Page kinds besides the common ones.
const (
	KindEvent      source.PageKind = "event"       // one meeting record, a part of its agenda
	KindMatterPart source.PageKind = "matter_part" // a matter's history, attachments or sponsors
	KindVotes      source.PageKind = "votes"       // one action's vote list
)

// Jurisdiction is Metro, the regional government.
var Jurisdiction = model.Jurisdiction{Slug: "oregon-metro", Name: "Metro (Portland area regional government)", Kind: "regional"}

// Adapter implements source.Adapter and source.Bundler.
type Adapter struct{}

// New returns the adapter.
func New() *Adapter { return &Adapter{} }

// UserAgent is sent to the Legistar API instead of civic's default. Its
// firewall (Akamai) answers 403 to any User-Agent holding a URL or words such
// as "github", "curl" or "Go-http-client", so this one names the project
// without a link. Checked against the live API on 2026-12-17.
const UserAgent = "civic/0.1 (open-source council vote tracker; mpKness/civic)"

// Info implements source.Adapter.
func (*Adapter) Info() source.Info {
	return source.Info{
		ID:           AdapterID,
		Name:         "Metro Council (Legistar)",
		Jurisdiction: Jurisdiction,
		Hosts:        []string{Host},
		Accept:       "application/json",
		UserAgent:    UserAgent,
	}
}

// ParserVersion implements source.Adapter. Bump when parse output changes.
func (*Adapter) ParserVersion() string { return "metro-council/1" }

// Classify implements source.Adapter.
func (*Adapter) Classify(u *url.URL) (source.PageKind, bool) {
	if !strings.EqualFold(u.Host, Host) {
		return "", false
	}
	rest, ok := strings.CutPrefix(u.Path, "/v1/"+Client+"/")
	if !ok {
		return "", false
	}
	parts := strings.Split(strings.Trim(rest, "/"), "/")
	switch {
	case len(parts) == 1 && parts[0] == "events":
		return source.KindAgendaIndex, true
	case len(parts) == 2 && parts[0] == "events" && isID(parts[1]):
		return KindEvent, true
	case len(parts) == 3 && parts[0] == "events" && isID(parts[1]) && parts[2] == "eventitems":
		return source.KindAgenda, true
	case len(parts) == 2 && parts[0] == "matters" && isID(parts[1]):
		return source.KindDocument, true
	case len(parts) == 3 && parts[0] == "matters" && isID(parts[1]) &&
		(parts[2] == "histories" || parts[2] == "attachments" || parts[2] == "sponsors"):
		return KindMatterPart, true
	case len(parts) == 3 && parts[0] == "eventitems" && isID(parts[1]) && parts[2] == "votes":
		return KindVotes, true
	}
	return "", false
}

func isID(s string) bool {
	_, err := strconv.Atoi(s)
	return err == nil && s != ""
}

// Seeds implements source.Adapter: the council's and work sessions' events in
// the window, newest first.
func (*Adapter) Seeds(q source.DiscoverQuery) ([]string, error) {
	return []string{EventsURL(q.Since, q.Until, 0)}, nil
}

// EventsURL lists council meetings and work sessions held on or after since
// and before until (both optional), skipping skip rows.
func EventsURL(since, until model.Date, skip int) string {
	filter := fmt.Sprintf("(EventBodyId eq %d or EventBodyId eq %d)", bodyCouncil, bodyWorkSession)
	if !since.IsZero() {
		filter += " and EventDate ge datetime'" + since.String() + "'"
	}
	if !until.IsZero() {
		next := model.DateOf(until.Time().AddDate(0, 0, 1))
		filter += " and EventDate lt datetime'" + next.String() + "'"
	}
	q := "$filter=" + escape(filter) + "&$orderby=" + escape("EventDate desc, EventId desc") + "&$top=" + strconv.Itoa(pageSize)
	if skip > 0 {
		q += "&$skip=" + strconv.Itoa(skip)
	}
	return APIBase + "/events?" + q
}

// escape percent-encodes an OData expression (spaces as %20, not +).
func escape(s string) string { return strings.ReplaceAll(url.QueryEscape(s), "+", "%20") }

// EventURL, EventItemsURL, MatterURL, VotesURL name API resources.
func EventURL(id int) string { return fmt.Sprintf("%s/events/%d", APIBase, id) }
func EventItemsURL(id int) string {
	return fmt.Sprintf("%s/events/%d/eventitems?AgendaNote=1&Attachments=1", APIBase, id)
}
func MatterURL(id int) string    { return fmt.Sprintf("%s/matters/%d", APIBase, id) }
func VotesURL(itemID int) string { return fmt.Sprintf("%s/eventitems/%d/votes", APIBase, itemID) }

// MatterPageURL is the matter's page on Metro's Legistar site.
func MatterPageURL(id int) string { return fmt.Sprintf("%s/gateway.aspx?M=L&ID=%d", InSite, id) }

// Parse implements source.Adapter for records that stand alone.
func (a *Adapter) Parse(rec model.SourceRecord, body []byte, q source.DiscoverQuery) (*source.Result, error) {
	return a.ParseBundle(rec, body, nil, q)
}

// Parts implements source.Bundler.
func (a *Adapter) Parts(rec model.SourceRecord, body []byte, have []source.Part) ([]string, error) {
	u, kind, err := a.kindOf(rec)
	if err != nil {
		return nil, err
	}
	switch kind {
	case source.KindAgenda:
		id, _ := strconv.Atoi(strings.Split(strings.TrimPrefix(u.Path, "/v1/"+Client+"/events/"), "/")[0])
		return []string{EventURL(id)}, nil
	case source.KindDocument:
		base := strings.TrimSuffix(APIBase+u.Path[len("/v1/"+Client):], "/")
		urls := []string{base + "/histories", base + "/attachments", base + "/sponsors"}
		for _, p := range have {
			if !strings.HasSuffix(strings.TrimSuffix(urlPath(p.Record), "/"), "/histories") {
				continue
			}
			var hs []history
			if err := json.Unmarshal(p.Body, &hs); err != nil {
				return nil, fmt.Errorf("metro: histories: %w", err)
			}
			for _, h := range hs {
				if h.wantsVotes() {
					urls = append(urls, VotesURL(h.ID))
				}
			}
		}
		return urls, nil
	}
	return nil, nil
}

// ParseBundle implements source.Bundler.
func (a *Adapter) ParseBundle(rec model.SourceRecord, body []byte, parts []source.Part, q source.DiscoverQuery) (*source.Result, error) {
	_, kind, err := a.kindOf(rec)
	if err != nil {
		return nil, err
	}
	switch kind {
	case source.KindAgendaIndex:
		return parseEvents(rec, body, q)
	case source.KindAgenda:
		return parseEventItems(rec, body, parts)
	case source.KindDocument:
		return parseMatter(rec, body, parts)
	}
	// Parts and single events are parsed with what needs them.
	return &source.Result{}, nil
}

func (a *Adapter) kindOf(rec model.SourceRecord) (*url.URL, source.PageKind, error) {
	u, err := url.Parse(firstNonEmpty(rec.FinalURL, rec.URL))
	if err != nil {
		return nil, "", err
	}
	kind, ok := a.Classify(u)
	if !ok {
		return nil, "", fmt.Errorf("metro: not a Metro Legistar URL: %s", u)
	}
	return u, kind, nil
}

func urlPath(rec model.SourceRecord) string {
	u, err := url.Parse(firstNonEmpty(rec.FinalURL, rec.URL))
	if err != nil {
		return ""
	}
	return u.Path
}

func firstNonEmpty(ss ...string) string {
	for _, s := range ss {
		if s != "" {
			return s
		}
	}
	return ""
}

var pacific = func() *time.Location {
	if loc, err := time.LoadLocation("America/Los_Angeles"); err == nil {
		return loc
	}
	return time.FixedZone("PT", -8*3600)
}()
