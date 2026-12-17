package metro

import (
	"encoding/json"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/mpKness/civic/internal/model"
	"github.com/mpKness/civic/internal/source"
)

// The Legistar Web API's JSON shapes, reduced to the fields civic reads.
// Dates come as local wall times without a zone ("2026-11-10T00:00:00").

type event struct {
	ID            int     `json:"EventId"`
	BodyID        int     `json:"EventBodyId"`
	BodyName      string  `json:"EventBodyName"`
	Date          string  `json:"EventDate"`
	Time          string  `json:"EventTime"`
	AgendaStatus  string  `json:"EventAgendaStatusName"`
	MinutesStatus string  `json:"EventMinutesStatusName"`
	AgendaFile    *string `json:"EventAgendaFile"`
	Comment       *string `json:"EventComment"`
	InSiteURL     string  `json:"EventInSiteURL"`
}

type eventItem struct {
	ID          int     `json:"EventItemId"`
	EventID     int     `json:"EventItemEventId"`
	Seq         int     `json:"EventItemAgendaSequence"`
	Number      *string `json:"EventItemAgendaNumber"`
	Title       *string `json:"EventItemTitle"`
	ActionName  *string `json:"EventItemActionName"`
	Consent     int     `json:"EventItemConsent"`
	MatterID    *int    `json:"EventItemMatterId"`
	MatterFile  *string `json:"EventItemMatterFile"`
	MatterType  *string `json:"EventItemMatterType"`
	MatterState *string `json:"EventItemMatterStatus"`
}

type matter struct {
	ID         int     `json:"MatterId"`
	File       string  `json:"MatterFile"`
	Title      *string `json:"MatterTitle"`
	TypeName   string  `json:"MatterTypeName"`
	StatusName string  `json:"MatterStatusName"`
	BodyName   string  `json:"MatterBodyName"`
	IntroDate  *string `json:"MatterIntroDate"`
	PassedDate *string `json:"MatterPassedDate"`
}

type history struct {
	ID           int     `json:"MatterHistoryId"`
	EventID      *int    `json:"MatterHistoryEventId"`
	AgendaNumber *string `json:"MatterHistoryAgendaNumber"`
	ActionDate   *string `json:"MatterHistoryActionDate"`
	ActionName   *string `json:"MatterHistoryActionName"`
	ActionText   *string `json:"MatterHistoryActionText"`
	BodyName     string  `json:"MatterHistoryActionBodyName"`
	PassedFlag   *int    `json:"MatterHistoryPassedFlag"`
	Consent      int     `json:"MatterHistoryConsent"`
	Mover        *string `json:"MatterHistoryMoverName"`
	Seconder     *string `json:"MatterHistorySeconderName"`
}

// wantsVotes reports whether the action was decided, so a vote list may exist.
func (h history) wantsVotes() bool { return h.PassedFlag != nil }

type attachment struct {
	Name string `json:"MatterAttachmentName"`
	Link string `json:"MatterAttachmentHyperlink"`
	Sort int    `json:"MatterAttachmentSort"`
}

type sponsor struct {
	Name string `json:"MatterSponsorName"`
	Seq  int    `json:"MatterSponsorSequence"`
}

type vote struct {
	PersonName string `json:"VotePersonName"`
	Value      string `json:"VoteValueName"`
	Sort       int    `json:"VoteSort"`
}

func str(p *string) string {
	if p == nil {
		return ""
	}
	return strings.TrimSpace(*p)
}

// localDate parses Legistar's zone-less timestamps.
func localDate(s string) model.Date {
	t, err := time.Parse("2006-01-02T15:04:05", strings.TrimSpace(s))
	if err != nil {
		return model.Date{}
	}
	return model.DateOf(t)
}

// startsAt combines the event's date with its "10:00 AM" time in Pacific time.
func startsAt(date, clock string) time.Time {
	d := localDate(date)
	if d.IsZero() {
		return time.Time{}
	}
	t, err := time.ParseInLocation("2006-01-02 3:04 PM", d.String()+" "+strings.ToUpper(strings.TrimSpace(clock)), pacific)
	if err != nil {
		return time.Time{}
	}
	return t.UTC()
}

func meetingKind(bodyID int) string {
	if bodyID == bodyWorkSession {
		return "work_session"
	}
	return "regular"
}

func meetingID(eventID int) string { return "event-" + strconv.Itoa(eventID) }

// parseEvents reads a page of events and follows each one's agenda items.
func parseEvents(rec model.SourceRecord, body []byte, q source.DiscoverQuery) (*source.Result, error) {
	var evs []event
	if err := json.Unmarshal(body, &evs); err != nil {
		return nil, fmt.Errorf("metro: events: %w", err)
	}
	res := &source.Result{}
	for _, e := range evs {
		if e.BodyID != bodyCouncil && e.BodyID != bodyWorkSession {
			continue
		}
		d := localDate(e.Date)
		if (!q.Since.IsZero() && d.Before(q.Since)) || (!q.Until.IsZero() && q.Until.Before(d)) {
			continue
		}
		res.Links = append(res.Links, source.Link{URL: EventItemsURL(e.ID), Kind: source.KindAgenda, Follow: true, Note: d.String()})
	}
	if len(evs) >= pageSize {
		skip := pageSize
		if u, err := url.Parse(firstNonEmpty(rec.FinalURL, rec.URL)); err == nil {
			if n, err := strconv.Atoi(u.Query().Get("$skip")); err == nil {
				skip += n
			}
		}
		res.Links = append(res.Links, source.Link{URL: EventsURL(q.Since, q.Until, skip), Kind: source.KindAgendaIndex, Follow: true, Note: "next page"})
	}
	return res, nil
}

// parseEventItems turns one meeting's items into an agenda. The event record
// itself arrives as a part.
func parseEventItems(rec model.SourceRecord, body []byte, parts []source.Part) (*source.Result, error) {
	var items []eventItem
	if err := json.Unmarshal(body, &items); err != nil {
		return nil, fmt.Errorf("metro: event items: %w", err)
	}
	var ev *event
	for _, p := range parts {
		var e event
		if json.Unmarshal(p.Body, &e) == nil && e.ID != 0 {
			ev = &e
		}
	}
	if ev == nil {
		return nil, fmt.Errorf("metro: event items %s: the meeting record is missing", rec.URL)
	}
	sess := model.AgendaSession{Meeting: model.Meeting{
		Date:           localDate(ev.Date),
		StartsAt:       startsAt(ev.Date, ev.Time),
		Kind:           meetingKind(ev.BodyID),
		AgendaURL:      ev.InSiteURL,
		ExternalID:     meetingID(ev.ID),
		SourceRecordID: rec.ID,
	}}
	if strings.Contains(strings.ToLower(ev.AgendaStatus+" "+str(ev.Comment)), "cancel") {
		sess.Status = "Cancelled"
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].Seq < items[j].Seq })
	res := &source.Result{}
	section := map[string]string{} // top-level number -> heading
	for _, it := range items {
		num := strings.TrimSuffix(str(it.Number), ".")
		title := str(it.Title)
		if num == "" && it.MatterID == nil {
			continue // logistics notes (how to join, how to testify)
		}
		top, _, nested := strings.Cut(num, ".")
		if !nested && it.MatterID == nil {
			section[top] = title
		}
		ai := model.AgendaItem{
			AgendaURL:      rec.URL,
			ExternalID:     "item-" + strconv.Itoa(it.ID),
			Seq:            len(sess.Items) + 1,
			Number:         num,
			Title:          title,
			Disposition:    str(it.ActionName),
			SourceRecordID: rec.ID,
		}
		if nested {
			ai.Section = section[top]
		}
		if it.Consent == 1 && ai.Section == "" {
			ai.Section = "Consent agenda"
		}
		if it.MatterID != nil {
			ai.DocumentNumber = str(it.MatterFile)
			ai.DocumentURL = MatterPageURL(*it.MatterID)
			ai.DocType = strings.ToLower(str(it.MatterType))
			res.Links = append(res.Links, source.Link{URL: MatterURL(*it.MatterID), Kind: source.KindDocument, Follow: true, Note: ai.DocumentNumber})
		}
		sess.Items = append(sess.Items, ai)
	}
	res.Agendas = []model.AgendaGraph{{URL: rec.URL, BodyName: bodyName(ev.BodyID, ev.BodyName), Sessions: []model.AgendaSession{sess}}}
	return res, nil
}

func bodyName(id int, name string) string {
	if id == bodyCouncil || id == bodyWorkSession {
		return "Council meeting" // both are the council; ResolveBody names it
	}
	return name
}

// parseMatter builds a document from a matter and its parts.
func parseMatter(rec model.SourceRecord, body []byte, parts []source.Part) (*source.Result, error) {
	var m matter
	if err := json.Unmarshal(body, &m); err != nil {
		return nil, fmt.Errorf("metro: matter: %w", err)
	}
	if m.ID == 0 || m.File == "" {
		return nil, fmt.Errorf("metro: matter %s has no file number", rec.URL)
	}
	var hs []history
	var atts []attachment
	var sps []sponsor
	votes := map[int][]vote{}
	haveHistory := false
	for _, p := range parts {
		path := strings.TrimSuffix(urlPath(p.Record), "/")
		switch {
		case strings.HasSuffix(path, "/histories"):
			haveHistory = json.Unmarshal(p.Body, &hs) == nil
		case strings.HasSuffix(path, "/attachments"):
			_ = json.Unmarshal(p.Body, &atts)
		case strings.HasSuffix(path, "/sponsors"):
			_ = json.Unmarshal(p.Body, &sps)
		case strings.HasSuffix(path, "/votes"):
			var vs []vote
			id, _ := strconv.Atoi(strings.Split(strings.TrimPrefix(path, "/v1/"+Client+"/eventitems/"), "/")[0])
			if json.Unmarshal(p.Body, &vs) == nil {
				votes[id] = vs
			}
		}
	}
	if !haveHistory {
		// Without the history a save would wipe the votes stored earlier.
		return nil, fmt.Errorf("metro: matter %s: its history is missing", m.File)
	}

	title := str(m.Title)
	d := model.Document{
		ExternalID:     m.File,
		DocType:        strings.ToLower(m.TypeName),
		Title:          title,
		ShortTitle:     shortTitle(title),
		Status:         normalizeStatus(m.StatusName),
		StatusRaw:      m.StatusName,
		CanonicalURL:   MatterPageURL(m.ID),
		SourceRecordID: rec.ID,
	}
	if d.Status == model.StatusPassed && m.PassedDate != nil {
		d.FinalActionDate = localDate(*m.PassedDate)
	}
	sort.SliceStable(sps, func(i, j int) bool { return sps[i].Seq < sps[j].Seq })
	var names []string
	for _, s := range sps {
		if n := canonicalName(s.Name); n != "" {
			names = append(names, n)
		}
	}
	d.IntroducedByText = strings.Join(names, "; ")

	g := model.DocumentGraph{Document: d}
	g.Identifiers = append(g.Identifiers, model.DocumentIdentifier{Scheme: "document_number", Value: m.File})
	if typ, num, ok := strings.Cut(m.File, " "); ok {
		switch typ {
		case "ORD":
			g.Identifiers = append(g.Identifiers, model.DocumentIdentifier{Scheme: "ordinance_number", Value: num})
		case "RES":
			g.Identifiers = append(g.Identifiers, model.DocumentIdentifier{Scheme: "resolution_number", Value: num})
		}
	}

	sort.SliceStable(hs, func(i, j int) bool {
		di, dj := str(hs[i].ActionDate), str(hs[j].ActionDate)
		if di != dj {
			return di < dj
		}
		return hs[i].ID < hs[j].ID
	})
	for i, h := range hs {
		on := localDate(str(h.ActionDate))
		raw := str(h.ActionName)
		e := model.EventGraph{
			Event: model.DocumentEvent{
				OccurredOn:     on,
				Seq:            i + 1,
				AgendaItemRef:  str(h.AgendaNumber),
				Action:         normalizeAction(raw, h.PassedFlag),
				ActionRaw:      raw,
				NotesRaw:       str(h.ActionText),
				SourceRecordID: rec.ID,
			},
			BodyName: h.BodyName,
		}
		if h.Consent == 1 {
			e.Event.AgendaKind = "Consent"
		}
		if h.EventID != nil && !on.IsZero() {
			e.Meeting = &model.Meeting{Date: on, ExternalID: meetingID(*h.EventID), SourceRecordID: rec.ID}
		}
		result := passedResult(h.PassedFlag)
		motion := -1
		// Legistar's action text ("A motion was made by ...") says what the
		// motion and roll call say, so keep it once: on the motion when there
		// is one, otherwise as the event's notes.
		question := raw
		if str(h.Mover) != "" || str(h.Seconder) != "" {
			e.Event.NotesRaw, question = "", ""
			e.Motions = append(e.Motions, model.Motion{
				Seq: 1, Kind: motionKind(raw), TextRaw: str(h.ActionText),
				MoverNameRaw: canonicalName(str(h.Mover)), SeconderNameRaw: canonicalName(str(h.Seconder)),
				Result: result, SourceRecordID: rec.ID,
			})
			motion = 0
		}
		if vs := votes[h.ID]; len(vs) > 0 {
			sort.SliceStable(vs, func(i, j int) bool { return vs[i].Sort < vs[j].Sort })
			rc := model.RollCallGraph{
				RollCall:    model.RollCall{Seq: 1, QuestionRaw: question, Result: result, SourceRecordID: rec.ID},
				MotionIndex: motion,
			}
			for _, v := range vs {
				rc.Votes = append(rc.Votes, model.Vote{NameRaw: canonicalName(v.PersonName), Value: normalizeVote(v.Value), ValueRaw: v.Value, SourceRecordID: rec.ID})
			}
			e.RollCalls = append(e.RollCalls, rc)
		}
		g.Events = append(g.Events, e)
	}

	sort.SliceStable(atts, func(i, j int) bool { return atts[i].Sort < atts[j].Sort })
	for _, a := range atts {
		if a.Link == "" {
			continue
		}
		g.Files = append(g.Files, model.DocumentFile{Kind: fileKind(a.Name), Label: a.Name, URL: a.Link, SourceRecordID: rec.ID})
	}
	return &source.Result{Documents: []model.DocumentGraph{g}}, nil
}

// shortTitle drops the "Resolution No. 26-5653 " lead-in Metro puts on titles.
func shortTitle(title string) string {
	if i := strings.Index(strings.ToLower(title), " for the purpose of "); i > 0 && i < 40 {
		return strings.TrimSpace(title[i+1:])
	}
	return ""
}

func normalizeStatus(s string) model.DocumentStatus {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "passed", "adopted", "approved":
		return model.StatusPassed
	case "failed":
		return model.StatusFailed
	case "withdrawn":
		return model.StatusWithdrawn
	case "filed", "received and filed":
		return model.StatusPlacedFile
	case "":
		return model.StatusUnknown
	}
	return model.StatusPending
}

func normalizeAction(raw string, passed *int) model.EventAction {
	a := strings.ToLower(raw)
	switch {
	case a == "":
		return model.ActionOther
	case strings.Contains(a, "adopt"):
		if passed != nil && *passed == 0 {
			return model.ActionFailed
		}
		return model.ActionAdopted
	case strings.Contains(a, "approv"), strings.Contains(a, "pass"):
		if passed != nil && *passed == 0 {
			return model.ActionFailed
		}
		return model.ActionPassed
	case strings.Contains(a, "fail"), strings.Contains(a, "reject"):
		return model.ActionFailed
	case strings.Contains(a, "amend"):
		return model.ActionAmended
	case strings.Contains(a, "continu"), strings.Contains(a, "postpone"):
		return model.ActionContinued
	case strings.Contains(a, "refer"):
		return model.ActionReferred
	case strings.Contains(a, "withdr"):
		return model.ActionWithdrawn
	case strings.Contains(a, "file"):
		return model.ActionPlacedOnFile
	case strings.Contains(a, "accept"):
		return model.ActionAccepted
	case strings.Contains(a, "first reading"), strings.Contains(a, "introduc"):
		return model.ActionIntroduced
	}
	return model.ActionOther
}

func motionKind(raw string) string {
	a := strings.ToLower(raw)
	switch {
	case strings.Contains(a, "amend"):
		return "amend"
	case strings.Contains(a, "refer"):
		return "refer"
	case strings.Contains(a, "adopt"), strings.Contains(a, "approv"), strings.Contains(a, "pass"):
		return "adopt"
	}
	return "other"
}

func passedResult(flag *int) model.MotionResult {
	switch {
	case flag == nil:
		return model.ResultUnstated
	case *flag == 1:
		return model.ResultPassed
	}
	return model.ResultFailed
}

func normalizeVote(s string) model.VoteValue {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "aye", "yes", "yea":
		return model.VoteYes
	case "nay", "no":
		return model.VoteNo
	case "abstain", "abstained":
		return model.VoteAbstain
	case "excused":
		return model.VoteExcused
	case "recused", "conflict":
		return model.VoteRecused
	}
	return model.VoteAbsent
}

func fileKind(name string) model.FileKind {
	n := strings.ToLower(name)
	switch {
	case strings.HasPrefix(n, "resolution no"), strings.HasPrefix(n, "ordinance no"):
		return model.FileText
	case strings.HasPrefix(n, "exhibit"):
		return model.FileExhibit
	case strings.Contains(n, "amendment"):
		return model.FileAmendment
	case strings.Contains(n, "presentation"), strings.Contains(n, "slides"):
		return model.FilePresentation
	case strings.Contains(n, "testimony"):
		return model.FileWrittenTestimony
	case strings.HasPrefix(n, "attachment"), strings.Contains(n, "staff report"), strings.Contains(n, "memo"):
		return model.FileSupplemental
	}
	return model.FileOther
}
