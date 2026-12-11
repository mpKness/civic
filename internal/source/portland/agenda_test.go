package portland

import (
	"net/url"
	"testing"
	"time"

	"github.com/mpKness/civic/internal/model"
	"github.com/mpKness/civic/internal/source"
)

func TestClassifyAgenda(t *testing.T) {
	a := New()
	for raw, want := range map[string]source.PageKind{
		"https://www.portland.gov/council/agenda":                                       source.KindAgendaIndex,
		"https://www.portland.gov/council/agenda/all?committee=950":                     source.KindAgendaIndex,
		"https://www.portland.gov/council/agenda/public-works-committee":                source.KindAgendaIndex,
		"https://www.portland.gov/council/agenda/committee-whole":                       source.KindAgendaIndex,
		"https://www.portland.gov/council/agenda/2026/12/9":                             source.KindAgenda,
		"https://www.portland.gov/council/agenda/committee-whole/2026/12/10#relation-1": source.KindAgenda,
		"https://www.portland.gov/council/agenda/testimony-order":                       "",
	} {
		u, _ := url.Parse(raw)
		got, ok := a.Classify(u)
		if got != want || ok != (want != "") {
			t.Errorf("Classify(%s) = %q, %v; want %q", raw, got, ok, want)
		}
	}
}

func TestParseAgenda(t *testing.T) {
	rec := model.SourceRecord{ID: 7, URL: "https://www.portland.gov/council/agenda/2026/12/9"}
	res, err := ParseAgenda(rec, readFixture(t, "agenda-council-2026-12-9.html"), source.DiscoverQuery{})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Agendas) != 1 {
		t.Fatalf("agendas = %d", len(res.Agendas))
	}
	g := res.Agendas[0]
	if g.BodyName != "City Council" || g.URL != rec.URL {
		t.Errorf("agenda = %q %q", g.BodyName, g.URL)
	}
	if len(g.Sessions) != 2 {
		t.Fatalf("sessions = %d, want 2", len(g.Sessions))
	}
	s1, s2 := g.Sessions[0], g.Sessions[1]
	if s1.Meeting.Date.String() != "2026-12-09" || !s1.Meeting.StartsAt.Equal(time.Date(2026, 12, 9, 17, 30, 0, 0, time.UTC)) ||
		s1.Meeting.ExternalID != "relation-26476" || s1.Status != "Recessed" {
		t.Errorf("session 1 = %+v status %q", s1.Meeting, s1.Status)
	}
	if s2.Meeting.Date.String() != "2026-12-10" || s2.Status != "" {
		t.Errorf("session 2 = %+v status %q", s2.Meeting, s2.Status)
	}

	// Items keep agenda order and section across both sessions.
	first := s1.Items[0]
	if first.Seq != 1 || first.Number != "1" || first.Section != "Agenda approval" || first.DocumentURL != "" ||
		first.Disposition != "Approved" {
		t.Errorf("item 1 = %+v", first)
	}
	consent := s1.Items[3]
	if consent.Number != "4" || consent.Section != "Consent agenda" || consent.DocumentNumber != "2026-413" ||
		consent.DocumentURL != "https://www.portland.gov/council/documents/report/accepted/2026-413" ||
		consent.DocType != "report" || consent.Disposition != "Confirmed" || consent.ExternalID == "" {
		t.Errorf("consent item = %+v", consent)
	}
	update := s1.Items[2]
	if update.Title != "Federal response update" || update.Note != "" {
		t.Errorf("update item = %+v", update)
	}
	second := s1.Items[6]
	if second.DocumentNumber != "2026-372" || second.TimeRequested != "30 minutes" || second.Note != "Second reading agenda item" ||
		second.Disposition != "Passed as amended" || second.Section != "Regular agenda" {
		t.Errorf("item 7 = %+v", second)
	}
	pre := s2.Items[0]
	if pre.Number != "" || pre.Section != "Pre-gavel" || pre.Title != "Human Rights Day" {
		t.Errorf("pre-gavel = %+v", pre)
	}
	if s2.Items[1].Number != "10" || s2.Items[1].DocType != "ordinance" {
		t.Errorf("item 10 = %+v", s2.Items[1])
	}
	if s2.Items[2].DocType != "emergency_ordinance" {
		t.Errorf("item 11 type = %q", s2.Items[2].DocType)
	}
	seq := 0
	for _, s := range g.Sessions {
		for _, it := range s.Items {
			seq++
			if it.Seq != seq || it.SourceRecordID != 7 || it.AgendaURL != rec.URL {
				t.Errorf("item %d: seq %d rec %d url %q", seq, it.Seq, it.SourceRecordID, it.AgendaURL)
			}
		}
	}

	// Every document on the agenda is linked.
	docs := 0
	for _, l := range res.Links {
		if l.Kind == source.KindDocument {
			docs++
		}
	}
	if docs != 10 {
		t.Errorf("document links = %d, want 10", docs)
	}
}

func TestParseCommitteeAgenda(t *testing.T) {
	rec := model.SourceRecord{URL: "https://www.portland.gov/council/agenda/public-works-committee/2026/12/8"}
	q := source.DiscoverQuery{Since: model.Date{Year: 2026, Month: 12, Day: 1}}
	res, err := ParseAgenda(rec, readFixture(t, "agenda-public-works-2026-12-8.html"), q)
	if err != nil {
		t.Fatal(err)
	}
	g := res.Agendas[0]
	if g.BodyName != "Public Works Committee" || len(g.Sessions) != 1 || g.Sessions[0].Meeting.Date.String() != "2026-12-08" {
		t.Fatalf("agenda = %q, %d sessions", g.BodyName, len(g.Sessions))
	}
	if n := len(g.Sessions[0].Items); n != 6 {
		t.Errorf("items = %d, want 6", n)
	}
	for _, l := range res.Links {
		if l.Kind == source.KindDocument && !l.Follow {
			t.Errorf("in-window document %s not followed", l.URL)
		}
	}
}

func TestAgendaBody(t *testing.T) {
	type want struct {
		name      string
		cancelled bool
	}
	// Title shapes seen across every council and committee agenda list.
	for in, w := range map[string]want{
		"December 9-10, 2026 Council agenda":                                     {"City Council", false},
		"September 30-October 1, 2026 Council agenda":                            {"City Council", false},
		"December 10, 2026 Finance and Governance Committee of the Whole agenda": {"Finance and Governance Committee of the Whole", false},
		"December 8, 2026 Public Works Committee agenda":                         {"Public Works Committee", false},
		"November 10, 2026 Public Works Committee agenda - CANCELLED":            {"Public Works Committee", true},
		"July 21, 2026 Community and Public Safety Committee agenda (Cancelled)": {"Community and Public Safety Committee", true},
		"October 13, 2026, Public Works Committee agenda":                        {"Public Works Committee", false},
		"October 21, 2026 Finance and Governance Committee of the Whole":         {"Finance and Governance Committee of the Whole", false},
		"June 10-11, 2026 Council agenda (regular and special meetings)":         {"City Council", false},
		"March 11, 2026 Council Agenda":                                          {"City Council", false},
		"November 5, 2025 Council Agenda - Cancelled":                            {"City Council", true},
		"July 16-17, 2025 Council Agenda (Special and Regular Meeting)":          {"City Council", false},
		"City Council":                        {"", false},
		"December 8, 2026 agenda (Cancelled)": {"", true},
	} {
		name, cancelled := agendaBody(in)
		if name != w.name || cancelled != w.cancelled {
			t.Errorf("agendaBody(%q) = %q, %v; want %q, %v", in, name, cancelled, w.name, w.cancelled)
		}
	}
}

// A cancelled agenda still lists its items, but its session has no status;
// the title is the only sign, so the session is marked cancelled.
func TestParseCancelledAgenda(t *testing.T) {
	rec := model.SourceRecord{URL: "https://www.portland.gov/council/agenda/public-works-committee/2026/11/10"}
	res, err := ParseAgenda(rec, readFixture(t, "agenda-public-works-2026-11-10-cancelled.html"), source.DiscoverQuery{})
	if err != nil {
		t.Fatal(err)
	}
	g := res.Agendas[0]
	if g.BodyName != "Public Works Committee" || len(g.Sessions) != 1 {
		t.Fatalf("agenda = %q, %d sessions", g.BodyName, len(g.Sessions))
	}
	s := g.Sessions[0]
	if s.Status != "Cancelled" || s.Meeting.Date.String() != "2026-11-10" || len(s.Items) == 0 {
		t.Errorf("session: status %q date %s items %d", s.Status, s.Meeting.Date, len(s.Items))
	}
}

func TestParseAgendaHome(t *testing.T) {
	now := time.Date(2026, 12, 5, 18, 0, 0, 0, time.UTC)
	q := source.DiscoverQuery{Since: model.Date{Year: 2026, Month: 11, Day: 1}, Now: now}
	res, err := ParseAgendaIndex(model.SourceRecord{URL: AgendaHomeURL}, readFixture(t, "agenda-home.html"), q)
	if err != nil {
		t.Fatal(err)
	}
	links := map[string]source.Link{}
	for _, l := range res.Links {
		links[l.URL] = l
	}
	if l := links[BaseURL+"/council/agenda/2026/12/9"]; l.Kind != source.KindAgenda || !l.Follow {
		t.Errorf("current agenda = %+v", l)
	}
	if l := links[BaseURL+"/council/agenda/2026/9/30"]; l.Kind != source.KindAgenda || l.Follow {
		t.Errorf("agenda before the window = %+v", l)
	}
	for _, c := range []string{"public-works-committee", "committee-whole", "city-life-committee"} {
		if l := links[BaseURL+"/council/agenda/"+c]; l.Kind != source.KindAgendaIndex || !l.Follow {
			t.Errorf("committee page %s = %+v", c, l)
		}
	}
	// The landing page already reaches before the window, so the full list isn't needed.
	if l, ok := links[BaseURL+"/council/agenda/all?committee=950"]; !ok || l.Follow {
		t.Errorf("full list = %+v (present %v)", l, ok)
	}
	if _, ok := links[BaseURL+"/council/agenda/testimony-order"]; ok {
		t.Error("testimony order page linked")
	}
}

func TestParseCommitteeAgendaList(t *testing.T) {
	// A window that starts before everything the page lists needs the full list.
	q := source.DiscoverQuery{Since: model.Date{Year: 2025, Month: 1, Day: 1}}
	rec := model.SourceRecord{URL: BaseURL + "/council/agenda/housing-and-permitting-committee"}
	res, err := ParseAgendaIndex(rec, readFixture(t, "agenda-housing-committee.html"), q)
	if err != nil {
		t.Fatal(err)
	}
	agendas, full := 0, false
	for _, l := range res.Links {
		switch {
		case l.Kind == source.KindAgenda:
			agendas++
			if !l.Follow {
				t.Errorf("in-window agenda %s not followed", l.URL)
			}
		case l.URL == BaseURL+"/council/agenda/all?committee=1052":
			full = l.Follow
		}
	}
	if agendas < 8 || !full {
		t.Errorf("agendas = %d, full list followed = %v", agendas, full)
	}
}

func TestParseAgendaAllPage(t *testing.T) {
	rec := model.SourceRecord{URL: BaseURL + "/council/agenda/all?committee=950"}
	body := readFixture(t, "agenda-all-page0.html")

	res, err := ParseAgendaIndex(rec, body, source.DiscoverQuery{Since: model.Date{Year: 2026, Month: 1, Day: 1}})
	if err != nil {
		t.Fatal(err)
	}
	var next *source.Link
	agendas := 0
	for i, l := range res.Links {
		if l.Note == "next page" {
			next = &res.Links[i]
		}
		if l.Kind == source.KindAgenda {
			agendas++
		}
	}
	if agendas != 20 {
		t.Errorf("agendas = %d, want 20", agendas)
	}
	if next == nil || next.URL != BaseURL+"/council/agenda/all?committee=950&page=1" || !next.Follow {
		t.Errorf("next = %+v", next)
	}

	// Once a page reaches before the window, later pages hold only older agendas.
	res, _ = ParseAgendaIndex(rec, body, source.DiscoverQuery{Since: model.Date{Year: 2026, Month: 10, Day: 1}})
	for _, l := range res.Links {
		if l.Note == "next page" && l.Follow {
			t.Error("followed next page past the window")
		}
	}
}

func TestWantAgenda(t *testing.T) {
	now := time.Date(2026, 12, 11, 7, 0, 0, 0, time.UTC) // Dec 10, 11 pm in Portland
	d := func(m time.Month, day int) model.Date { return model.Date{Year: 2026, Month: m, Day: day} }
	cases := []struct {
		date model.Date
		q    source.DiscoverQuery
		want bool
	}{
		{d(12, 16), source.DiscoverQuery{Since: d(11, 1), Until: d(11, 30), Now: now}, false}, // historical window
		{d(12, 16), source.DiscoverQuery{Since: d(11, 1), Now: now}, true},
		{d(12, 10), source.DiscoverQuery{Since: d(12, 11), Now: now}, true}, // today in Portland
		{d(12, 9), source.DiscoverQuery{Since: d(12, 11), Now: now}, false},
		{d(12, 9), source.DiscoverQuery{}, true},
	}
	for _, c := range cases {
		if got := wantAgenda(c.date, c.q); got != c.want {
			t.Errorf("wantAgenda(%s, %+v) = %v", c.date, c.q, got)
		}
	}
}
