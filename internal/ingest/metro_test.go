package ingest

import (
	"context"
	"testing"

	"github.com/mpKness/civic/internal/model"
	"github.com/mpKness/civic/internal/source"
	"github.com/mpKness/civic/internal/source/metro"
	"github.com/mpKness/civic/internal/source/portland"
)

const metroData = "../../metro/testdata/"

func TestMetroCrawlBuildsDocumentsFromParts(t *testing.T) {
	ctx := context.Background()
	day := model.Date{Year: 2026, Month: 11, Day: 10}
	files := map[string]string{
		metro.EventsURL(day, day, 0):           metroData + "events.json",
		metro.EventItemsURL(3748):              metroData + "event-3748-eventitems.json",
		metro.EventURL(3748):                   metroData + "event-3748.json",
		metro.MatterURL(6944):                  metroData + "matter-6944.json",
		metro.MatterURL(6944) + "/histories":   metroData + "matter-6944-histories.json",
		metro.MatterURL(6944) + "/attachments": metroData + "matter-6944-attachments.json",
		metro.MatterURL(6944) + "/sponsors":    metroData + "matter-6944-sponsors.json",
		metro.VotesURL(42124):                  metroData + "eventitem-42124-votes.json",
	}
	in, tr := newTestIngester(t, files)
	tr.accept = map[string]string{}
	tr.agent = map[string]string{}
	in.Registry = source.NewRegistry(portland.New(), metro.New())

	stats, err := in.Crawl(ctx, source.DiscoverQuery{Since: day, Until: day}, CrawlOptions{AdapterID: metro.AdapterID})
	if err != nil || len(stats.Errors) != 0 {
		t.Fatalf("crawl: %+v %v", stats, err)
	}
	if stats.Documents != 1 || stats.Agendas != 1 || len(stats.Unresolved) != 0 {
		t.Errorf("stats = %+v", stats)
	}
	for u, accept := range tr.accept {
		if u != "https://webapi.legistar.com/robots.txt" && accept != "application/json" {
			t.Errorf("%s sent Accept %q", u, accept)
		}
	}

	// Legistar's firewall refuses User-Agents with a link in them.
	for u, ua := range tr.agent {
		if ua != metro.UserAgent {
			t.Errorf("%s sent User-Agent %q", u, ua)
		}
	}

	db := in.Store.DB()
	var yes, people, linked int
	db.QueryRow(`SELECT count(*) FROM vote WHERE value = 'yes' AND person_id IS NOT NULL`).Scan(&yes)
	db.QueryRow(`SELECT count(DISTINCT v.person_id) FROM vote v`).Scan(&people)
	// The document's action and the agenda point at the same meeting row.
	db.QueryRow(`SELECT count(*) FROM document_event e JOIN agenda_item a ON a.meeting_id = e.meeting_id
		WHERE a.document_number = 'RES 26-5653'`).Scan(&linked)
	if yes != 6 || people != 7 || linked != 1 {
		t.Errorf("yes votes %d, people %d, linked %d", yes, people, linked)
	}
	var slug, kind string
	db.QueryRow(`SELECT b.slug, j.kind FROM body b JOIN jurisdiction j ON j.id = b.jurisdiction_id JOIN meeting m ON m.body_id = b.id`).Scan(&slug, &kind)
	if slug != "metro-council" || kind != "regional" {
		t.Errorf("meeting body %s in a %s jurisdiction", slug, kind)
	}

	// Reparse rebuilds the same rows from stored parts, without the network.
	count := func() []int {
		var out []int
		for _, tbl := range []string{"document", "document_event", "motion", "roll_call", "vote", "meeting", "agenda_item", "document_file"} {
			var n int
			db.QueryRow(`SELECT count(*) FROM ` + tbl).Scan(&n)
			out = append(out, n)
		}
		return out
	}
	before := count()
	hits := 0
	for _, n := range tr.hits {
		hits += n
	}
	in2 := New(in.Store, in.Raw, in.Fetcher, in.Registry, nil)
	rs, err := in2.Reparse(ctx, metro.AdapterID)
	if err != nil || len(rs.Errors) != 0 || rs.Documents != 1 {
		t.Fatalf("reparse: %+v %v", rs, err)
	}
	after := count()
	for i := range before {
		if before[i] != after[i] {
			t.Fatalf("reparse changed counts: %v -> %v", before, after)
		}
	}
	after2 := 0
	for _, n := range tr.hits {
		after2 += n
	}
	if after2 != hits {
		t.Error("reparse used the network")
	}
}
