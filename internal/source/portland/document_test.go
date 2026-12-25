package portland

import (
	"os"
	"strings"
	"testing"

	"github.com/mpKness/civic/internal/model"
	"github.com/mpKness/civic/internal/source"
)

const fixtureURL = "https://www.portland.gov/council/documents/ordinance/title-17-bulk-fuel-terminal-capacity-reduction-regulations"

func load2026312(t *testing.T) (*model.DocumentGraph, []source.Link) {
	t.Helper()
	body, err := os.ReadFile("testdata/document-2026-312.html")
	if err != nil {
		t.Fatal(err)
	}
	rec := model.SourceRecord{ID: 7, URL: fixtureURL, FinalURL: "https://www.portland.gov/council/documents/ordinance/passed/192251"}
	g, links, err := ParseDocument(rec, body)
	if err != nil {
		t.Fatal(err)
	}
	return g, links
}

func TestDocumentHeader(t *testing.T) {
	g, _ := load2026312(t)
	d := g.Document
	checks := []struct{ name, got, want string }{
		{"external id", d.ExternalID, "2026-312"},
		{"doc type", d.DocType, "ordinance"},
		{"title", d.Title, "Add Bulk Fuel Terminal Capacity Reduction Regulations Code to reduce Critical Energy Infrastructure Hub fuel storage by 2036 in support of hazard mitigation (add Code Chapter 17.112)"},
		{"status raw", d.StatusRaw, "Passed"},
		{"status", string(d.Status), "passed"},
		{"introduced by", d.IntroducedByText, "Mayor Keith Wilson"},
		{"department", d.Department, "Planning and Sustainability (BPS)"},
		{"canonical", d.CanonicalURL, "https://www.portland.gov/council/documents/ordinance/passed/192251"},
		{"final action", d.FinalActionDate.String(), "2026-11-12"},
		{"effective", d.EffectiveDate.String(), "2026-12-12"},
		{"document_number", g.Identifier("document_number"), "2026-312"},
		{"ordinance_number", g.Identifier("ordinance_number"), "192251"},
		{"short title", d.ShortTitle, ""},
		{"summary", d.Summary, "The purpose of the proposed regulations is to support risk reduction and management in the CEI Hub by requiring bulk fuel terminals to reduce their storage capacity by at least 20 percent by December 1, 2036."},
	}
	for _, c := range checks {
		if c.got != c.want {
			t.Errorf("%s = %q, want %q", c.name, c.got, c.want)
		}
	}
	if !d.AmendedByBody {
		t.Error("expected AmendedByBody")
	}
	if d.AdapterID != AdapterID || d.SourceRecordID != 7 {
		t.Errorf("provenance: adapter %q record %d", d.AdapterID, d.SourceRecordID)
	}
	// The page text for search holds the ordinance itself but not the
	// history table.
	if !strings.Contains(g.Text, "storage capacity") || strings.Contains(g.Text, "Document history") {
		t.Errorf("text (%d bytes) missing the body or holding the history", len(g.Text))
	}
	t.Logf("search text: %d bytes", len(g.Text))
}

func TestDocumentFilesAndAmendments(t *testing.T) {
	g, links := load2026312(t)
	if len(g.Files) != 12 {
		t.Fatalf("files = %d, want 12", len(g.Files))
	}
	wantKinds := map[string]model.FileKind{
		"Ordinance - as amended":                               model.FileText,
		"Exhibit A - as amended":                               model.FileExhibit,
		"Presentation (September 24, 2026)":                    model.FilePresentation,
		"Testimony list (September 24, 2026)":                  model.FileTestimonyList,
		"Written testimony":                                    model.FileWrittenTestimony,
		"Supplemental Information – ECONW Memo 1 Model Review": model.FileSupplemental,
	}
	for _, f := range g.Files {
		if k, ok := wantKinds[f.Label]; ok && f.Kind != k {
			t.Errorf("%q kind = %s, want %s", f.Label, f.Kind, k)
		}
		if !strings.HasPrefix(f.URL, "https://www.portland.gov/sites/default/files/council-documents/2026/") {
			t.Errorf("file url %q", f.URL)
		}
		if f.SourceRecordID != 7 {
			t.Errorf("file %q lacks provenance", f.Label)
		}
	}
	last := g.Files[11]
	if last.Label != "Written testimony" || last.SizeText != "69.91 MB" {
		t.Errorf("last file = %+v", last)
	}

	if len(g.Amendments) != 9 {
		t.Fatalf("amendments = %d, want 9", len(g.Amendments))
	}
	byLabel := map[string]model.Amendment{}
	for _, a := range g.Amendments {
		byLabel[a.Label] = a
	}
	for label, want := range map[string]struct{ status, date string }{
		"Kanal 2":  {"approved", "2026-10-07"},
		"Novick 4": {"approved", "2026-10-07"},
		"Green/Pirtle-Guiney/Kanal/Clark/Koyama Lane 2": {"approved_and_failed", "2026-10-01"},
		"Green/Pirtle-Guiney/Kanal/Clark/Koyama Lane 1": {"withdrawn", ""},
		"Novick 1": {"withdrawn", ""},
		"Kanal 1":  {"withdrawn", ""},
	} {
		a, ok := byLabel[label]
		if !ok {
			t.Errorf("missing amendment %q", label)
			continue
		}
		if a.Status != want.status || a.OfferedOn.String() != want.date {
			t.Errorf("%q = status %q date %q, want %q %q", label, a.Status, a.OfferedOn, want.status, want.date)
		}
	}
	// The technical memo has no "X amendment - label" shape; it is kept whole.
	if !strings.HasPrefix(g.Amendments[0].Label, "Bulk Fuel Terminal Capacity Reduction Regulations") || g.Amendments[0].Status != "" {
		t.Errorf("memo amendment = %+v", g.Amendments[0])
	}

	var testimony, files int
	for _, l := range links {
		switch l.Kind {
		case source.KindTestimony:
			testimony++
			if l.URL != "https://www.portland.gov/council/documents/ordinance/passed/192251/testimony" || !l.Follow {
				t.Errorf("testimony link = %+v", l)
			}
		case source.KindFile:
			files++
			if l.Follow {
				t.Errorf("files must not be auto-followed: %s", l.URL)
			}
		}
	}
	if testimony != 1 || files != 21 {
		t.Errorf("links: testimony %d files %d", testimony, files)
	}
}

func TestDocumentHistory(t *testing.T) {
	g, _ := load2026312(t)
	if len(g.Events) != 5 {
		t.Fatalf("events = %d, want 5", len(g.Events))
	}
	type ev struct {
		date, action, raw string
		amended           bool
		motions, rolls    int
		agendaURL, ref    string
	}
	want := []ev{
		{"2026-09-24", "continued", "Continued", false, 0, 0, "https://www.portland.gov/council/agenda/2026/9/23", "relation-25444"},
		{"2026-10-01", "continued", "Continued as amended", true, 2, 2, "https://www.portland.gov/council/agenda/2026/9/30", "relation-25614"},
		{"2026-10-07", "continued", "Continued as amended", true, 4, 2, "https://www.portland.gov/council/agenda/2026/10/7", "relation-25703"},
		{"2026-11-05", "passed_to_second_reading", "Passed to second reading as amended", true, 1, 1, "https://www.portland.gov/council/agenda/2026/11/4", "relation-26141"},
		{"2026-11-12", "passed", "Passed as amended", true, 0, 1, "https://www.portland.gov/council/agenda/2026/11/12", "relation-26200"},
	}
	for i, w := range want {
		e := g.Events[i]
		got := ev{e.Event.OccurredOn.String(), string(e.Event.Action), e.Event.ActionRaw, e.Event.AmendedAction,
			len(e.Motions), len(e.RollCalls), "", e.Event.AgendaItemRef}
		if e.Meeting != nil {
			got.agendaURL = e.Meeting.AgendaURL
			if e.Meeting.Date != e.Event.OccurredOn {
				t.Errorf("event %d: meeting date %s != event date %s", i, e.Meeting.Date, e.Event.OccurredOn)
			}
		}
		if got != w {
			t.Errorf("event %d:\n got %+v\nwant %+v", i, got, w)
		}
		if e.BodyName != "City Council" || e.Event.AgendaKind != "Time certain" || e.Event.Seq != i+1 {
			t.Errorf("event %d: body %q kind %q seq %d", i, e.BodyName, e.Event.AgendaKind, e.Event.Seq)
		}
	}

	// Sept 24: notes only, verbatim.
	if n := g.Events[0].Event.NotesRaw; n != "Oral record is closed.\nWritten record will close October 1, 2026 at 12:00 pm.\nContinued to October 1, 2026 at 2:00 pm time certain." {
		t.Errorf("notes = %q", n)
	}

	// Oct 1: a divided question. One motion, two roll calls on it.
	oct1 := g.Events[1]
	m := oct1.Motions[0]
	if m.MoverNameRaw != "Green" || m.SeconderNameRaw != "Koyama Lane" || m.Kind != "amend" ||
		m.AmendmentLabel != "Green/Pirtle-Guiney/Kanal/Clark/Koyama Lane 2" || m.Result != model.ResultUnstated {
		t.Errorf("oct 1 motion = %+v", m)
	}
	if oct1.Motions[1].AmendmentLabel != "Novick 1" || oct1.Motions[1].Result != model.ResultNotCalled {
		t.Errorf("oct 1 motion 2 = %+v", oct1.Motions[1])
	}
	r0, r1 := oct1.RollCalls[0], oct1.RollCalls[1]
	if r0.MotionIndex != 0 || r0.RollCall.QuestionRaw != "Amendment 2-Remove Aviation Fuel Exemption" || r0.RollCall.Result != model.ResultFailed {
		t.Errorf("oct 1 roll call 0 = %+v", r0.RollCall)
	}
	assertTally(t, "oct 1 rc0", r0.Votes, 6, 6, 0)
	assertVote(t, r0.Votes, "Koyama Lane", model.VoteYes)
	assertVote(t, r0.Votes, "Dunphy", model.VoteNo)
	if r1.MotionIndex != 0 || !strings.HasPrefix(r1.RollCall.QuestionRaw, "Amendments 1-Directive for alternative approaches") || r1.RollCall.Result != model.ResultUnstated {
		t.Errorf("oct 1 roll call 1 = %+v", r1.RollCall)
	}
	assertTally(t, "oct 1 rc1", r1.Votes, 10, 2, 0)
	if !strings.Contains(oct1.Event.NotesRaw, "Councilor Clark requested to divide the question") ||
		!strings.Contains(oct1.Event.NotesRaw, "Item continued as amended to October 7, 2026 at 10:00 am time certain.") {
		t.Errorf("oct 1 notes = %q", oct1.Event.NotesRaw)
	}

	// Oct 7: four motions; two withdrawn, two with tallies.
	oct7 := g.Events[2]
	results := []model.MotionResult{model.ResultWithdrawn, model.ResultUnstated, model.ResultWithdrawn, model.ResultUnstated}
	labels := []string{"Novick 1", "Novick 4", "Kanal 1", "Kanal 2"}
	for i, mo := range oct7.Motions {
		if mo.Result != results[i] || mo.AmendmentLabel != labels[i] {
			t.Errorf("oct 7 motion %d = %+v", i, mo)
		}
	}
	if oct7.RollCalls[0].MotionIndex != 1 || oct7.RollCalls[1].MotionIndex != 3 {
		t.Errorf("oct 7 roll calls attach to %d, %d", oct7.RollCalls[0].MotionIndex, oct7.RollCalls[1].MotionIndex)
	}
	assertTally(t, "oct 7 Novick 4", oct7.RollCalls[0].Votes, 8, 4, 0)
	assertTally(t, "oct 7 Kanal 2", oct7.RollCalls[1].Votes, 10, 2, 0)

	// Nov 5: substitute motion, 11 aye, 1 absent.
	nov5 := g.Events[3]
	if nov5.Motions[0].Kind != "substitute" || nov5.Motions[0].MoverNameRaw != "Dunphy" || nov5.Motions[0].SeconderNameRaw != "Pirtle-Guiney" {
		t.Errorf("nov 5 motion = %+v", nov5.Motions[0])
	}
	assertTally(t, "nov 5", nov5.RollCalls[0].Votes, 11, 0, 1)
	assertVote(t, nov5.RollCalls[0].Votes, "Clark", model.VoteAbsent)

	// Nov 12: final passage from the structured list, no motion.
	nov12 := g.Events[4]
	rc := nov12.RollCalls[0]
	if rc.MotionIndex != -1 || rc.RollCall.Result != model.ResultPassed {
		t.Errorf("nov 12 roll call = %+v", rc)
	}
	assertTally(t, "nov 12", rc.Votes, 10, 0, 2)
	assertVote(t, rc.Votes, "Zimmerman", model.VoteAbsent)
	if nov12.Event.NotesRaw != "" {
		t.Errorf("nov 12 notes = %q", nov12.Event.NotesRaw)
	}

	// Every vote carries provenance and a raw value.
	for _, e := range g.Events {
		for _, r := range e.RollCalls {
			for _, v := range r.Votes {
				if v.SourceRecordID != 7 && v.SourceRecordID != 0 {
					t.Errorf("vote %+v provenance", v)
				}
				if v.ValueRaw == "" || v.NameRaw == "" {
					t.Errorf("vote %+v missing raw fields", v)
				}
			}
		}
	}
}

func assertTally(t *testing.T, name string, votes []model.Vote, yes, no, absent int) {
	t.Helper()
	got := map[model.VoteValue]int{}
	for _, v := range votes {
		got[v.Value]++
	}
	if got[model.VoteYes] != yes || got[model.VoteNo] != no || got[model.VoteAbsent] != absent || len(votes) != yes+no+absent {
		t.Errorf("%s tally = %v (n=%d), want yes %d no %d absent %d", name, got, len(votes), yes, no, absent)
	}
}

func assertVote(t *testing.T, votes []model.Vote, name string, want model.VoteValue) {
	t.Helper()
	for _, v := range votes {
		if v.NameRaw == name {
			if v.Value != want {
				t.Errorf("%s voted %s, want %s", name, v.Value, want)
			}
			return
		}
	}
	t.Errorf("%s not in roll call", name)
}

func TestClassify(t *testing.T) {
	a := New()
	cases := map[string]source.PageKind{
		fixtureURL: source.KindDocument,
		"https://www.portland.gov/council/documents/ordinance/passed/192251/testimony":      source.KindTestimony,
		"https://www.portland.gov/council/documents":                                        source.KindDocumentIndex,
		"https://www.portland.gov/council/documents/ordinance/x/testimony/5227923576192900": KindTestimonyItem,
		"https://www.portland.gov/council/documents/past?page=3":                            source.KindDocumentIndex,
		"https://www.portland.gov/council/agenda/2026/9/23":                                 source.KindAgenda,
		"https://www.portland.gov/sites/default/files/council-documents/2026/x.pdf":         source.KindFile,
	}
	reg := source.NewRegistry(a)
	for u, want := range cases {
		_, got, err := reg.Match(u)
		if err != nil || got != want {
			t.Errorf("%s: %s %v, want %s", u, got, err, want)
		}
	}
	if _, _, err := reg.Match("https://example.com/council/documents"); err == nil {
		t.Error("foreign host matched")
	}
}

func TestParseTallyText(t *testing.T) {
	votes := parseTally("Aye (2): Councilor Green, Koyama Lane; Nay (1): Ryan; Abstain (1): Smith")
	if len(votes) != 4 || votes[0].NameRaw != "Green" || votes[1].NameRaw != "Koyama Lane" || votes[3].Value != model.VoteAbstain {
		t.Errorf("votes = %+v", votes)
	}
	if c := TallyCounts("(Aye (6): a; Nay (6): b)"); c["Aye"] != 6 || c["Nay"] != 6 {
		t.Errorf("counts = %v", c)
	}
}

func parseFixture(t *testing.T, name string) *model.DocumentGraph {
	t.Helper()
	body, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	g, _, err := ParseDocument(model.SourceRecord{ID: 1, URL: "https://www.portland.gov/x"}, body)
	if err != nil {
		t.Fatal(err)
	}
	return g
}

func TestCommitteeReferral(t *testing.T) {
	g := parseFixture(t, "document-2026-398-report.html")
	if g.Document.ExternalID != "2026-398" || g.Document.DocType != "report" || g.Document.ShortTitle != "" {
		t.Errorf("document = %+v", g.Document)
	}
	// Referred by committee, then scheduled before the full Council.
	if len(g.Events) != 2 || g.Events[1].BodyName != "City Council" || g.Events[1].Event.OccurredOn.String() != "2026-12-03" {
		t.Fatalf("events = %+v", g.Events)
	}
	e := g.Events[0]
	if e.BodyName != "Finance and Governance Committee of the Whole" || e.Event.Action != model.ActionReferred ||
		e.Meeting.AgendaURL != "https://www.portland.gov/council/agenda/committee-whole/2026/11/12" {
		t.Errorf("event = %+v / %q / %+v", e.Event, e.BodyName, e.Meeting)
	}
	if len(e.Motions) != 1 || e.Motions[0].Kind != "refer" || e.Motions[0].MoverNameRaw != "Smith" || len(e.RollCalls) != 1 {
		t.Errorf("motions = %+v rollcalls = %d", e.Motions, len(e.RollCalls))
	}
	assertTally(t, "referral", e.RollCalls[0].Votes, 9, 0, 3)
}

func TestPendingEmergencyOrdinance(t *testing.T) {
	g := parseFixture(t, "document-pending-ordinance.html")
	d := g.Document
	if d.ExternalID != "2026-433" || d.DocType != "emergency_ordinance" || !d.FinalActionDate.IsZero() || len(g.Identifiers) != 1 {
		t.Errorf("document = %+v ids = %+v", d, g.Identifiers)
	}
	if len(g.Events) != 1 || g.Events[0].Event.OccurredOn.String() != "2026-12-03" || len(g.Events[0].Motions) != 0 {
		t.Errorf("events = %+v", g.Events)
	}
}

func TestSummarize(t *testing.T) {
	long := strings.Repeat("word ", 100)
	cases := []struct{ in, want string }{
		{"", ""},
		{"This ordinance does one thing.", "This ordinance does one thing."},
		{"First sentence here. Second one. Third.", "First sentence here. Second one. Third."},
		{"Short. " + long, "Short. " + strings.TrimSpace(long[:summaryMax-len("Short. ")-4]) + "…"},
	}
	for _, c := range cases {
		got := summarize(c.in)
		if len(got) > summaryMax+len("…") {
			t.Errorf("summarize(%.30q) is %d long", c.in, len(got))
		}
		if c.want != "" && c.in != "Short. "+long && got != c.want {
			t.Errorf("summarize(%.30q) = %q, want %q", c.in, got, c.want)
		}
	}
	// Stops after the sentence that reaches half the cap.
	a := strings.Repeat("a", 170) + "."
	if got := summarize(a + " Next sentence. And more."); got != a {
		t.Errorf("summarize kept more than needed: %q", got)
	}
}

// Speakers' names on public communication pages and appointees' bios must
// not reach the search index.
func TestPrivatePagesHaveNoSearchText(t *testing.T) {
	page := func(badge, title string) string {
		return `<html><head><link rel="canonical" href="https://www.portland.gov/council/documents/x/1"></head><body>
<h1 class="page-title">` + title + `</h1><div id="block-cloudy-content"><article>
<span class="badge">` + badge + `</span><div class="field--name-field-full-document-title">` + title + `</div>
<p>Jane Example - Shelters near my house on SE Example St</p></article></div></body></html>`
	}
	for _, c := range []struct {
		badge, title string
		want         bool
	}{
		{"Public communication", "Public comment", false},
		{"Ordinance", "Appoint members to the Example Board", false},
		{"Ordinance", "Fund shelters", true},
	} {
		g, _, err := ParseDocument(model.SourceRecord{ID: 1, URL: "https://www.portland.gov/council/documents/x/1"}, []byte(page(c.badge, c.title)))
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.Contains(g.Text, "Jane Example"); got != c.want {
			t.Errorf("%s %q (type %q): text has the name = %v, want %v", c.badge, c.title, g.Document.DocType, got, c.want)
		}
	}
}
