package metro

import (
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/mpKness/civic/internal/model"
	"github.com/mpKness/civic/internal/source"
)

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func part(t *testing.T, u, name string) source.Part {
	return source.Part{Record: model.SourceRecord{URL: u}, Body: fixture(t, name)}
}

func TestClassify(t *testing.T) {
	a := New()
	cases := map[string]source.PageKind{
		EventsURL(model.Date{Year: 2026, Month: 1, Day: 1}, model.Date{}, 0): source.KindAgendaIndex,
		EventURL(3748):                   KindEvent,
		EventItemsURL(3748):              source.KindAgenda,
		MatterURL(6944):                  source.KindDocument,
		MatterURL(6944) + "/histories":   KindMatterPart,
		MatterURL(6944) + "/attachments": KindMatterPart,
		VotesURL(42124):                  KindVotes,
		"https://webapi.legistar.com/v1/seattle/matters/1": "",
		"https://www.portland.gov/council/documents":       "",
	}
	for raw, want := range cases {
		u, _ := url.Parse(raw)
		got, ok := a.Classify(u)
		if got != want || ok != (want != "") {
			t.Errorf("Classify(%s) = %q, %v; want %q", raw, got, ok, want)
		}
	}
}

func TestEventsURL(t *testing.T) {
	got := EventsURL(model.Date{Year: 2021, Month: 1, Day: 1}, model.Date{Year: 2021, Month: 12, Day: 31}, 1000)
	for _, want := range []string{"EventBodyId%20eq%20138", "datetime%272021-01-01%27", "lt%20datetime%272022-01-01%27", "$top=1000", "$skip=1000"} {
		if !strings.Contains(got, want) {
			t.Errorf("EventsURL = %s, missing %s", got, want)
		}
	}
	if strings.Contains(got, "+") {
		t.Errorf("spaces must be %%20 for OData: %s", got)
	}
}

func TestParseEvents(t *testing.T) {
	res, err := New().Parse(model.SourceRecord{URL: EventsURL(model.Date{}, model.Date{}, 0)}, fixture(t, "events.json"), source.DiscoverQuery{Since: model.Date{Year: 2026, Month: 11, Day: 6}})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, l := range res.Links {
		got = append(got, l.URL)
	}
	want := []string{EventItemsURL(3741), EventItemsURL(3748)} // Nov 5 is before the window
	if strings.Join(got, " ") != strings.Join(want, " ") {
		t.Errorf("links = %v, want %v", got, want)
	}
}

func TestEventItemsNeedTheEvent(t *testing.T) {
	a := New()
	rec := model.SourceRecord{ID: 7, URL: EventItemsURL(3748)}
	urls, err := a.Parts(rec, nil, nil)
	if err != nil || len(urls) != 1 || urls[0] != EventURL(3748) {
		t.Fatalf("Parts = %v, %v", urls, err)
	}
	if _, err := a.ParseBundle(rec, fixture(t, "event-3748-eventitems.json"), nil, source.DiscoverQuery{}); err == nil {
		t.Error("want an error without the meeting record")
	}
}

func TestParseEventItems(t *testing.T) {
	ev := `{"EventId":3748,"EventBodyId":138,"EventBodyName":"Council meeting","EventDate":"2026-11-10T00:00:00","EventTime":"10:00 AM","EventAgendaStatusName":"Final","EventInSiteURL":"https://oregonmetro.legistar.com/MeetingDetail.aspx?LEGID=3748"}`
	rec := model.SourceRecord{ID: 7, URL: EventItemsURL(3748)}
	res, err := New().ParseBundle(rec, fixture(t, "event-3748-eventitems.json"),
		[]source.Part{{Record: model.SourceRecord{URL: EventURL(3748)}, Body: []byte(ev)}}, source.DiscoverQuery{})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Agendas) != 1 || len(res.Agendas[0].Sessions) != 1 {
		t.Fatalf("agendas = %+v", res.Agendas)
	}
	g := res.Agendas[0]
	if g.BodyName != "Council meeting" {
		t.Errorf("body = %q", g.BodyName)
	}
	s := g.Sessions[0]
	m := s.Meeting
	if m.Date.String() != "2026-11-10" || m.ExternalID != "event-3748" || m.Kind != "regular" {
		t.Errorf("meeting = %+v", m)
	}
	if got := m.StartsAt.UTC().Format("15:04"); got != "18:00" {
		t.Errorf("starts at %s UTC, want 18:00 (10 AM Pacific)", got)
	}
	var nums []string
	for _, it := range s.Items {
		nums = append(nums, it.Number)
	}
	if got := strings.Join(nums, ","); got != "1,2,3,5,5.1,6" {
		t.Errorf("item numbers = %s", got)
	}
	var res1 model.AgendaItem
	for _, it := range s.Items {
		if it.Number == "5.1" {
			res1 = it
		}
	}
	if res1.DocumentNumber != "RES 26-5653" || res1.Section != "Resolutions" || res1.Disposition != "adopted" || res1.DocType != "resolution" {
		t.Errorf("item 5.1 = %+v", res1)
	}
	if len(res.Links) != 1 || res.Links[0].URL != MatterURL(6944) || !res.Links[0].Follow {
		t.Errorf("links = %+v", res.Links)
	}
}

func TestMatterParts(t *testing.T) {
	a := New()
	rec := model.SourceRecord{URL: MatterURL(6316)}
	urls, _ := a.Parts(rec, nil, nil)
	if len(urls) != 3 {
		t.Fatalf("first round = %v", urls)
	}
	urls, _ = a.Parts(rec, nil, []source.Part{part(t, MatterURL(6316)+"/histories", "matter-6316-histories.json")})
	// The amendment (no decision) needs no votes; the final approval does.
	if got := urls[len(urls)-1]; len(urls) != 4 || got != VotesURL(37313) {
		t.Errorf("second round = %v", urls)
	}
}

func TestParseMatterSplitVote(t *testing.T) {
	parts := []source.Part{
		part(t, MatterURL(6316)+"/histories", "matter-6316-histories.json"),
		part(t, MatterURL(6316)+"/attachments", "matter-6316-attachments.json"),
		{Record: model.SourceRecord{URL: MatterURL(6316) + "/sponsors"}, Body: []byte("[]")},
		part(t, VotesURL(37313), "eventitem-37313-votes.json"),
	}
	res, err := New().ParseBundle(model.SourceRecord{ID: 9, URL: MatterURL(6316)}, fixture(t, "matter-6316.json"), parts, source.DiscoverQuery{})
	if err != nil {
		t.Fatal(err)
	}
	g := res.Documents[0]
	d := g.Document
	if d.ExternalID != "ORD 25-1539" || d.DocType != "ordinance" || d.Status != model.StatusPassed || d.FinalActionDate.String() != "2025-12-16" {
		t.Errorf("document = %+v", d)
	}
	if !strings.HasPrefix(d.ShortTitle, "For the Purpose of Consolidating") {
		t.Errorf("short title = %q", d.ShortTitle)
	}
	if g.Identifier("ordinance_number") != "25-1539" || d.CanonicalURL != MatterPageURL(6316) {
		t.Errorf("identifiers = %+v, url %s", g.Identifiers, d.CanonicalURL)
	}
	if len(g.Events) != 2 {
		t.Fatalf("events = %d", len(g.Events))
	}
	amend, final := g.Events[0], g.Events[1]
	if amend.Event.Action != model.ActionAmended || len(amend.RollCalls) != 0 || amend.Motions[0].MoverNameRaw != "Christine Lewis" {
		t.Errorf("amendment = %+v", amend)
	}
	if final.Event.Action != model.ActionPassed || final.Meeting.ExternalID != "event-3502" || final.Event.AgendaItemRef != "4.1" {
		t.Errorf("final = %+v", final.Event)
	}
	if final.Motions[0].SeconderNameRaw != "Juan Carlos González" {
		t.Errorf("seconder = %q, want the roster's spelling", final.Motions[0].SeconderNameRaw)
	}
	rc := final.RollCalls[0]
	if rc.MotionIndex != 0 || rc.RollCall.Result != model.ResultPassed || len(rc.Votes) != 7 {
		t.Fatalf("roll call = %+v", rc)
	}
	tally := map[model.VoteValue][]string{}
	for _, v := range rc.Votes {
		tally[v.Value] = append(tally[v.Value], v.NameRaw)
	}
	if len(tally[model.VoteYes]) != 5 || strings.Join(tally[model.VoteNo], "") != "Mary Nolan" || strings.Join(tally[model.VoteExcused], "") != "Gerritt Rosenthal" {
		t.Errorf("tally = %v", tally)
	}
	if len(g.Files) != 4 || g.Files[0].Kind != model.FileText || g.Files[0].Label != "Ordinance No. 25-1539" {
		t.Errorf("files = %+v", g.Files)
	}
}

func TestParseMatterNeedsHistory(t *testing.T) {
	_, err := New().ParseBundle(model.SourceRecord{URL: MatterURL(6944)}, fixture(t, "matter-6944.json"), nil, source.DiscoverQuery{})
	if err == nil {
		t.Error("a matter without its history must not be saved over the stored one")
	}
}

func TestRosterAndBodies(t *testing.T) {
	a := New()
	if s := a.ResolveBody("Council work session"); s.Slug != "metro-council" || s.Kind != "council" {
		t.Errorf("work session body = %+v", s)
	}
	r, _ := a.Roster()
	districts := map[string]int{}
	for _, e := range r {
		if e.End == "" {
			districts[e.Role+e.District]++
		}
	}
	if len(districts) != 7 {
		t.Errorf("current seats = %v, want a president and six districts", districts)
	}
	for seat, n := range districts {
		if n != 1 {
			t.Errorf("seat %s has %d current members", seat, n)
		}
	}
}
