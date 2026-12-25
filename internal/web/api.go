package web

import (
	"errors"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"

	"github.com/mpKness/civic/internal/model"
	"github.com/mpKness/civic/internal/privacy"
	"github.com/mpKness/civic/internal/store"
)

// The JSON API returns view models built for the UI. Testimony names pass
// through the privacy policy here, so withheld names never reach the browser.

type documentListJSON struct {
	Documents []documentSummaryJSON `json:"documents"`
	More      bool                  `json:"more"`
	Offset    int                   `json:"offset"`
	Limit     int                   `json:"limit"`
}

type documentSummaryJSON struct {
	Number       string `json:"number"`
	DocType      string `json:"docType"`
	Title        string `json:"title"`
	ShortTitle   string `json:"shortTitle,omitempty"`
	Status       string `json:"status"`
	StatusRaw    string `json:"statusRaw"`
	LastActivity string `json:"lastActivity"`
	Events       int    `json:"events"`
	Council      string `json:"council,omitempty"` // council (body slug) of the document's jurisdiction
	// Snippet is page text around the search words, which sit between
	// \u0002 and \u0003; only on search results that match the page text.
	Snippet string `json:"snippet,omitempty"`
	glanceFields
}

type facetsJSON struct {
	Statuses []string         `json:"statuses"`
	DocTypes []string         `json:"docTypes"`
	Areas    []areaFacetJSON  `json:"areas"`  // areas with approved documents
	Topics   []topicCountJSON `json:"topics"` // topics with documents, most first
}

type documentJSON struct {
	Number          string           `json:"number"`
	Identifiers     []identifierJSON `json:"identifiers"`
	DocType         string           `json:"docType"`
	Title           string           `json:"title"`
	ShortTitle      string           `json:"shortTitle,omitempty"`
	Status          string           `json:"status"`
	StatusRaw       string           `json:"statusRaw"`
	AmendedByBody   bool             `json:"amendedByBody"`
	IntroducedBy    string           `json:"introducedBy,omitempty"`
	Department      string           `json:"department,omitempty"`
	Summary         string           `json:"summary,omitempty"`
	Topic           *topicJSON       `json:"topic,omitempty"`
	Emergency       bool             `json:"emergency,omitempty"`
	CleanTitle      string           `json:"cleanTitle,omitempty"` // title without the emergency mark
	FinalActionDate string           `json:"finalActionDate,omitempty"`
	EffectiveDate   string           `json:"effectiveDate,omitempty"`
	Tally           *tallyJSON       `json:"tally,omitempty"` // latest main roll call
	FirstHeard      string           `json:"firstHeard,omitempty"`
	Next            string           `json:"next,omitempty"` // next scheduled date
	SecondReading   bool             `json:"secondReading,omitempty"`
	SourceURL       string           `json:"sourceUrl,omitempty"`
	Council         string           `json:"council,omitempty"` // council (body slug) of the document's jurisdiction
	FetchedAt       string           `json:"fetchedAt,omitempty"`
	Issues          []issueRefJSON   `json:"issues"` // approved issues it belongs to
	Events          []eventJSON      `json:"events"`
	Amendments      []amendmentJSON  `json:"amendments"`
	Files           []fileJSON       `json:"files"`
	Testimony       testimonyJSON    `json:"testimony"`
	Links           []linkJSON       `json:"links"`      // approved and suggested, both directions
	References      []referenceJSON  `json:"references"` // what the text cites, matched or not
	Areas           []areaJSON       `json:"areas"`      // areas of the city: approved, and suggested for the admin
	Places          []placeJSON      `json:"places"`     // places the page names
}

type issueRefJSON struct {
	Slug  string `json:"slug"`
	Title string `json:"title"`
}

type referenceJSON struct {
	Kind    string `json:"kind"` // ordinance, resolution, document, code
	Value   string `json:"value"`
	Context string `json:"context"`
	// Target: the stored document's number, or the listed one's source URL;
	// neither for unmatched references and code chapters.
	Target    string `json:"target,omitempty"`
	ListedURL string `json:"listedUrl,omitempty"`
	Status    string `json:"status"` // stored, listed, unmatched, code
	CitedBy   int    `json:"citedBy"`
}

type identifierJSON struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

type eventJSON struct {
	Seq        int            `json:"seq"`
	Date       string         `json:"date"`
	Body       string         `json:"body"`
	AgendaKind string         `json:"agendaKind,omitempty"`
	AgendaItem string         `json:"agendaItem,omitempty"`
	AgendaURL  string         `json:"agendaUrl,omitempty"`
	Meeting    string         `json:"meeting,omitempty"` // UI path of the meeting page
	Action     string         `json:"action"`
	ActionRaw  string         `json:"actionRaw"`
	Outcome    string         `json:"outcome"`      // plain bucket: passed, failed, delayed, advanced, referred, withdrawn, heard
	Label      string         `json:"outcomeLabel"` // plain word for the outcome
	Motions    []motionJSON   `json:"motions"`
	RollCalls  []rollCallJSON `json:"rollCalls"` // not tied to a motion
	Notes      []string       `json:"notes"`
}

type motionJSON struct {
	Text      string         `json:"text"`
	Amendment string         `json:"amendment,omitempty"`
	Mover     *nameJSON      `json:"mover,omitempty"`
	Seconder  *nameJSON      `json:"seconder,omitempty"`
	Result    string         `json:"result,omitempty"`
	RollCalls []rollCallJSON `json:"rollCalls"`
}

type nameJSON struct {
	Name       string `json:"name"`
	Slug       string `json:"slug,omitempty"`       // councilor page, when the name matched someone
	Unresolved bool   `json:"unresolved,omitempty"` // matched no one in the roster
}

type rollCallJSON struct {
	Question string          `json:"question,omitempty"`
	Result   string          `json:"result,omitempty"`
	Groups   []voteGroupJSON `json:"groups"`
}

type voteGroupJSON struct {
	Label string     `json:"label"` // as the source wrote it, e.g. "Aye"
	Value string     `json:"value"` // normalized: yes, no, abstain, absent, ...
	Names []nameJSON `json:"names"`
}

type amendmentJSON struct {
	Label     string `json:"label"`
	Status    string `json:"status,omitempty"`
	StatusRaw string `json:"statusRaw,omitempty"`
	OfferedOn string `json:"offeredOn,omitempty"`
	URL       string `json:"url,omitempty"`
}

type fileJSON struct {
	Kind       string `json:"kind"`
	Label      string `json:"label"`
	URL        string `json:"url"`
	Size       string `json:"size,omitempty"`
	Downloaded bool   `json:"downloaded"`
}

// testimonyJSON carries no withheld names: individuals reach the browser
// only as counts, or as the group they named.
type testimonyJSON struct {
	Total         int                 `json:"total"`
	Counts        []positionCountJSON `json:"counts"`
	Organizations []testimonyItemJSON `json:"organizations"` // organizations and officials, by name
	Affiliated    []testimonyItemJSON `json:"affiliated"`    // individuals who named a group; name is the group
	Private       privateJSON         `json:"private"`       // everyone else, counted by position
}

type privateJSON struct {
	Total  int                 `json:"total"`
	Counts []positionCountJSON `json:"counts"`
}

type positionCountJSON struct {
	Position string `json:"position"`
	Count    int    `json:"count"`
}

type testimonyItemJSON struct {
	Name     string `json:"name"`
	Position string `json:"position"`
	Count    int    `json:"count"`
}

func (s *Server) listDocuments(w http.ResponseWriter, r *http.Request) {
	f, topic, ok := s.documentFilter(w, r)
	if !ok {
		return
	}
	docs, more, err := s.findDocuments(r, f, topic)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	list, err := s.summariesJSON(r, docs)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, documentListJSON{Documents: list, More: more, Offset: f.Offset, Limit: f.Limit})
}

// documentFilter reads the document list's query parameters (q, status,
// type, area, since, until, limit, offset, view, sort, council) and the
// topic. It answers the request itself and returns false when one is bad.
func (s *Server) documentFilter(w http.ResponseWriter, r *http.Request) (store.DocumentFilter, string, bool) {
	q := r.URL.Query()
	council, ok := s.councilParam(w, r)
	if !ok {
		return store.DocumentFilter{}, "", false
	}
	f := store.DocumentFilter{
		Query:          q.Get("q"),
		Status:         q.Get("status"),
		DocType:        q.Get("type"),
		JurisdictionID: jurisdictionOf(council),
	}
	var err error
	if a := q.Get("area"); a != "" {
		layer, name, ok := strings.Cut(a, ":")
		if !ok || layer == "" || name == "" {
			s.badRequest(w, "area must be layer:name, e.g. council_district:3")
			return f, "", false
		}
		f.AreaLayer, f.AreaName = layer, name
	}
	if f.Since, err = optDate(q.Get("since")); err != nil {
		s.badRequest(w, "since: "+err.Error())
		return f, "", false
	}
	if f.Until, err = optDate(q.Get("until")); err != nil {
		s.badRequest(w, "until: "+err.Error())
		return f, "", false
	}
	if f.Limit, err = optInt(q.Get("limit"), 50); err != nil || f.Limit < 1 || f.Limit > 200 {
		s.badRequest(w, "limit must be 1 to 200")
		return f, "", false
	}
	if f.Offset, err = optInt(q.Get("offset"), 0); err != nil || f.Offset < 0 {
		s.badRequest(w, "offset must be 0 or more")
		return f, "", false
	}
	switch q.Get("view") {
	case "":
	case "upcoming":
		// Scheduled after today: the latest history entry is in the future.
		if t := addDays(today(), 1); f.Since.Before(t) {
			f.Since = t
		}
	case "emergency":
		f.Emergency = true
	case "close":
		f.CloseVotes, f.CloseMargin = true, closeMargin
	default:
		s.badRequest(w, "view must be upcoming, emergency or close")
		return f, "", false
	}
	// A search lists the best matches first unless asked for the newest.
	switch q.Get("sort") {
	case "":
		if strings.TrimSpace(f.Query) != "" {
			f.Sort = store.SortRelevance
		}
	case store.SortRelevance, store.SortNewest:
		f.Sort = q.Get("sort")
	default:
		s.badRequest(w, "sort must be relevance or newest")
		return f, "", false
	}
	return f, q.Get("topic"), true
}

// findDocuments returns f's page of documents, on topic when it is set.
func (s *Server) findDocuments(r *http.Request, f store.DocumentFilter, topic string) ([]store.DocumentSummary, bool, error) {
	if topic == "" {
		return s.store.ListDocuments(r.Context(), f)
	}
	return s.documentsOnTopic(r, f, topic)
}

// summariesJSON turns document rows into list entries with their glance
// fields.
func (s *Server) summariesJSON(r *http.Request, docs []store.DocumentSummary) ([]documentSummaryJSON, error) {
	out := make([]documentSummaryJSON, 0, len(docs))
	councils := s.councilSlugs(r)
	ids := make([]model.ID, 0, len(docs))
	for _, d := range docs {
		ids = append(ids, d.ID)
	}
	glances, err := s.store.DocumentGlances(r.Context(), ids, today())
	if err != nil {
		return nil, err
	}
	for _, d := range docs {
		out = append(out, documentSummaryJSON{
			Number: d.ExternalID, DocType: d.DocType, Title: d.Title, ShortTitle: d.ShortTitle,
			Status: string(d.Status), StatusRaw: d.StatusRaw, LastActivity: d.LastActivity.String(), Events: d.Events,
			Council: councils[d.JurisdictionID], Snippet: d.Snippet,
			glanceFields: glanceOf(d.DocType, d.Title, d.ShortTitle, glances[d.ID]),
		})
	}
	return out, nil
}

// documentsOnTopic returns f's page of documents on topic. Topics are
// worked out in Go, not stored, so this reads every matching row; there are
// a few thousand documents at most.
func (s *Server) documentsOnTopic(r *http.Request, f store.DocumentFilter, topic string) ([]store.DocumentSummary, bool, error) {
	limit, offset := f.Limit, f.Offset
	f.Limit, f.Offset = allRows, 0
	all, _, err := s.store.ListDocuments(r.Context(), f)
	if err != nil {
		return nil, false, err
	}
	var kept []store.DocumentSummary
	for _, d := range all {
		_, clean := emergencyTitle(d.DocType, d.Title)
		if k, _ := topicFor(d.Department, clean); k == topic {
			kept = append(kept, d)
		}
	}
	if offset >= len(kept) {
		return nil, false, nil
	}
	end := min(offset+limit, len(kept))
	return kept[offset:end], len(kept) > end, nil
}

// allRows is a limit that reads every row.
const allRows = 1 << 30

// topicCounts counts f's documents by topic, most first.
func (s *Server) topicCounts(r *http.Request, f store.DocumentFilter) ([]topicCountJSON, error) {
	f.Limit, f.Offset = allRows, 0
	all, _, err := s.store.ListDocuments(r.Context(), f)
	if err != nil {
		return nil, err
	}
	counts := map[string]int{}
	for _, d := range all {
		_, clean := emergencyTitle(d.DocType, d.Title)
		if k, _ := topicFor(d.Department, clean); k != "" {
			counts[k]++
		}
	}
	out := []topicCountJSON{}
	for _, t := range topicLabels() {
		if n := counts[t.Key]; n > 0 {
			out = append(out, topicCountJSON{topicJSON: t, Count: n})
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Count > out[j].Count })
	return out, nil
}

func (s *Server) facets(w http.ResponseWriter, r *http.Request) {
	council, ok := s.councilParam(w, r)
	if !ok {
		return
	}
	st, types, err := s.store.DocumentFacets(r.Context(), jurisdictionOf(council))
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	areas, err := s.store.ApprovedAreas(r.Context())
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	topics, err := s.topicCounts(r, store.DocumentFilter{JurisdictionID: jurisdictionOf(council)})
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, facetsJSON{Statuses: nonNil(st), DocTypes: nonNil(types), Areas: areaFacets(areas), Topics: topics})
}

func (s *Server) getDocument(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	key := r.PathValue("number")
	ids, err := s.store.FindDocuments(ctx, key)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	if len(ids) == 0 {
		writeError(w, http.StatusNotFound, "no document "+strconv.Quote(key))
		return
	}
	g, err := s.store.LoadDocument(ctx, ids[0])
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "no document "+strconv.Quote(key))
		return
	}
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	names, err := s.store.PersonNames(ctx)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	ts, err := s.store.Testimony(ctx, g.Document.ID)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	bodies, err := s.store.Bodies(ctx)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	out := s.documentView(g, names, bodies, ts, s.policyFor(r))
	out.Council = s.councilSlugs(r)[g.Document.JurisdictionID]
	if rec, err := s.store.SourceRecordByID(ctx, g.Document.SourceRecordID); err == nil {
		if out.SourceURL == "" {
			out.SourceURL = httpURL(rec.URL)
		}
		out.FetchedAt = rec.FetchedAt.UTC().Format("2006-01-02T15:04:05Z")
	}
	if issues, err := s.store.IssuesForDocument(ctx, g.Document.ID); err == nil {
		for _, i := range issues {
			out.Issues = append(out.Issues, issueRefJSON{Slug: i.Slug, Title: i.Title})
		}
	}
	if out.Links, err = s.documentLinks(r, g.Document.ID); err != nil {
		s.serverError(w, r, err)
		return
	}
	if out.Areas, err = s.documentAreas(r, g.Document.ID); err != nil {
		s.serverError(w, r, err)
		return
	}
	out.Places = placesView(g.Places)
	if gl, err := s.store.DocumentGlances(ctx, []model.ID{g.Document.ID}, today()); err == nil {
		if x := gl[g.Document.ID]; x != nil {
			f := glanceOf(g.Document.DocType, g.Document.Title, g.Document.ShortTitle, x)
			out.Tally, out.FirstHeard, out.Next, out.SecondReading = f.Tally, f.FirstHeard, f.Next, f.SecondReading
		}
	}
	refs, err := s.store.ResolveReferences(ctx, g.Document.ID)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	out.References = []referenceJSON{}
	for _, x := range refs {
		rj := referenceJSON{Kind: x.Kind, Value: x.Value, Context: x.Context, CitedBy: x.CitedBy}
		switch {
		case x.Kind == "code":
			rj.Status = "code"
		case x.Target != 0:
			rj.Status, rj.Target = "stored", x.TargetExternalID
		case x.Listed != nil:
			rj.Status, rj.ListedURL = "listed", httpURL(x.Listed.URL)
		default:
			rj.Status = "unmatched"
		}
		out.References = append(out.References, rj)
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) documentView(g *model.DocumentGraph, names map[model.ID]string, bodies map[model.ID]model.Body, ts []model.Testimony, policy privacy.Policy) documentJSON {
	d := g.Document
	out := documentJSON{
		Number: d.ExternalID, DocType: d.DocType, Title: d.Title, ShortTitle: d.ShortTitle,
		Status: string(d.Status), StatusRaw: d.StatusRaw, AmendedByBody: d.AmendedByBody,
		IntroducedBy: d.IntroducedByText, Department: d.Department,
		FinalActionDate: d.FinalActionDate.String(), EffectiveDate: d.EffectiveDate.String(),
		SourceURL:   httpURL(d.CanonicalURL),
		Identifiers: []identifierJSON{}, Issues: []issueRefJSON{}, Events: []eventJSON{},
		Amendments: []amendmentJSON{}, Files: []fileJSON{},
	}
	out.Summary = d.Summary
	var clean string
	out.Emergency, clean = emergencyTitle(d.DocType, d.Title)
	if clean != d.Title {
		out.CleanTitle = clean
	}
	out.Topic = topicOf(d.Department, clean)
	for _, x := range g.Identifiers {
		out.Identifiers = append(out.Identifiers, identifierJSON{Label: identifierLabel(x.Scheme), Value: x.Value})
	}
	for _, e := range g.Events {
		out.Events = append(out.Events, eventView(e, names, bodies))
	}
	for _, a := range g.Amendments {
		out.Amendments = append(out.Amendments, amendmentJSON{Label: a.Label, Status: a.Status, StatusRaw: a.StatusRaw, OfferedOn: a.OfferedOn.String(), URL: httpURL(a.FileURL)})
	}
	for _, f := range g.Files {
		out.Files = append(out.Files, fileJSON{Kind: string(f.Kind), Label: f.Label, URL: httpURL(f.URL), Size: f.SizeText, Downloaded: f.FetchedRecordID != 0})
	}
	out.Testimony = s.testimonyView(ts, policy)
	return out
}

func (s *Server) testimonyView(ts []model.Testimony, policy privacy.Policy) testimonyJSON {
	out := testimonyJSON{Total: len(ts), Counts: []positionCountJSON{}, Organizations: []testimonyItemJSON{}, Affiliated: []testimonyItemJSON{}, Private: privateJSON{Counts: []positionCountJSON{}}}
	counts := map[string]int{}
	for _, t := range ts {
		pos := t.PositionRaw
		if pos == "" {
			pos = privacy.NoPosition
		}
		counts[pos]++
	}
	for p, n := range counts {
		out.Counts = append(out.Counts, positionCountJSON{Position: p, Count: n})
	}
	sort.Slice(out.Counts, func(i, j int) bool {
		if out.Counts[i].Count != out.Counts[j].Count {
			return out.Counts[i].Count > out.Counts[j].Count
		}
		return out.Counts[i].Position < out.Counts[j].Position
	})
	g := privacy.Group(ts, policy)
	for _, e := range g.Named {
		out.Organizations = append(out.Organizations, testimonyItemJSON{Name: e.Name, Position: e.Position, Count: e.Count})
	}
	for _, e := range g.Affiliated {
		out.Affiliated = append(out.Affiliated, testimonyItemJSON{Name: e.Name, Position: e.Position, Count: e.Count})
	}
	out.Private.Total = g.PrivateTotal
	for _, e := range g.Private {
		out.Private.Counts = append(out.Private.Counts, positionCountJSON{Position: e.Position, Count: e.Count})
	}
	return out
}

func eventView(e model.EventGraph, names map[model.ID]string, bodies map[model.ID]model.Body) eventJSON {
	ev := eventJSON{
		Seq: e.Event.Seq, Date: e.Event.OccurredOn.String(), Body: e.BodyName,
		AgendaKind: e.Event.AgendaKind, AgendaItem: e.Event.AgendaItemRef,
		Action: string(e.Event.Action), ActionRaw: e.Event.ActionRaw,
		Motions: []motionJSON{}, RollCalls: []rollCallJSON{}, Notes: []string{},
	}
	ev.Outcome, ev.Label = outcomeOf(e.Event.Action)
	if e.Meeting != nil {
		ev.AgendaURL = agendaURL(e.Meeting.AgendaURL)
		if b, ok := bodies[e.Meeting.BodyID]; ok && !e.Meeting.Date.IsZero() {
			ev.Meeting = meetingPath(e.Meeting.Date, b.Slug)
		}
	}
	byMotion := map[int][]rollCallJSON{}
	for _, rc := range e.RollCalls {
		byMotion[rc.MotionIndex] = append(byMotion[rc.MotionIndex], rollCallView(rc, names))
	}
	for i, m := range e.Motions {
		ev.Motions = append(ev.Motions, motionJSON{
			Text: m.TextRaw, Amendment: m.AmendmentLabel, Result: string(m.Result),
			Mover: personName(names, m.MoverNameRaw, m.MoverPersonID), Seconder: personName(names, m.SeconderNameRaw, m.SeconderPersonID),
			RollCalls: nonNil(byMotion[i]),
		})
	}
	ev.RollCalls = nonNil(byMotion[-1])
	for _, n := range strings.Split(e.Event.NotesRaw, "\n") {
		if n = strings.TrimSpace(n); n != "" {
			ev.Notes = append(ev.Notes, n)
		}
	}
	return ev
}

// meetingPath is the UI path of a body's meeting on a date.
func meetingPath(d model.Date, bodySlug string) string {
	return "/meetings/" + d.String() + "/" + url.PathEscape(bodySlug)
}

// agendaURL drops links that only point at the site's home page, which the
// source shows for meetings whose agenda isn't published yet.
func agendaURL(raw string) string {
	u := httpURL(raw)
	if p, err := url.Parse(u); err != nil || p.Path == "" || p.Path == "/" {
		return ""
	}
	return u
}

func rollCallView(rc model.RollCallGraph, names map[model.ID]string) rollCallJSON {
	out := rollCallJSON{Question: rc.RollCall.QuestionRaw, Result: string(rc.RollCall.Result), Groups: []voteGroupJSON{}}
	idx := map[string]int{}
	for _, v := range rc.Votes {
		label := v.ValueRaw
		if label == "" {
			label = string(v.Value)
		}
		i, ok := idx[label]
		if !ok {
			i = len(out.Groups)
			idx[label] = i
			out.Groups = append(out.Groups, voteGroupJSON{Label: label, Value: string(v.Value), Names: []nameJSON{}})
		}
		out.Groups[i].Names = append(out.Groups[i].Names, *personName(names, v.NameRaw, v.PersonID))
	}
	return out
}

// personName shows the source's own wording and flags names that matched no
// one in the roster. It returns nil when the source recorded no name.
func personName(names map[model.ID]string, raw string, id model.ID) *nameJSON {
	if raw == "" {
		return nil
	}
	n := &nameJSON{Name: raw, Unresolved: id == 0}
	if id != 0 && names[id] != "" {
		n.Slug = store.Slug(names[id])
	}
	return n
}

// httpURL passes through only absolute http(s) URLs, so scraped links can't
// carry javascript: or other schemes into the UI.
func httpURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return ""
	}
	return u.String()
}

func identifierLabel(scheme string) string {
	l := strings.ReplaceAll(scheme, "_", " ")
	if l == "" {
		return l
	}
	return strings.ToUpper(l[:1]) + l[1:]
}

func optDate(s string) (model.Date, error) {
	if s == "" {
		return model.Date{}, nil
	}
	return model.ParseDate(s)
}

func optInt(s string, def int) (int, error) {
	if s == "" {
		return def, nil
	}
	return strconv.Atoi(s)
}

func nonNil[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}
