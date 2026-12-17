package web

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/mpKness/civic/internal/model"
	"github.com/mpKness/civic/internal/store"
)

// addRegion adds a second government with its own council, member and vote.
func addRegion(t *testing.T, st *store.Store) {
	t.Helper()
	ctx := context.Background()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	city := model.Body{JurisdictionID: 1, Slug: "council", Name: "City Council", Kind: "council"}
	must(st.EnsureBody(ctx, &city)) // the test store's council, now marked as one
	j := model.Jurisdiction{Slug: "region", Name: "The Region", Kind: "regional"}
	must(st.EnsureJurisdiction(ctx, &j))
	council := model.Body{JurisdictionID: j.ID, Slug: "region-council", Name: "Region Council", Kind: "council"}
	must(st.EnsureBody(ctx, &council))
	p := model.Person{DisplayName: "Ria Region"}
	must(st.EnsurePerson(ctx, &p))
	must(st.AddMembership(ctx, model.Membership{PersonID: p.ID, BodyID: council.ID, Role: "councilor", District: "1"}))
	rec := model.SourceRecord{URL: "https://region.test/m/1", FetchedAt: time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC),
		HTTPStatus: 200, SHA256: "def", Size: 3, AdapterID: "region"}
	must(st.InsertSourceRecord(ctx, &rec))
	day := model.Date{Year: 2026, Month: 12, Day: 1}
	must(st.SaveDocument(ctx, &model.DocumentGraph{
		Document: model.Document{JurisdictionID: j.ID, AdapterID: "region", ExternalID: "RES 26-1", DocType: "resolution",
			Title: "Regional thing", Status: model.StatusPassed, SourceRecordID: rec.ID},
		Events: []model.EventGraph{{
			Event:   model.DocumentEvent{BodyID: council.ID, OccurredOn: day, Action: model.ActionAdopted},
			Meeting: &model.Meeting{BodyID: council.ID, Date: day, ExternalID: "event-1"},
			RollCalls: []model.RollCallGraph{{MotionIndex: -1, Votes: []model.Vote{
				{NameRaw: "Ria Region", PersonID: p.ID, Value: model.VoteYes, ValueRaw: "Aye"}}}},
		}},
	}))
}

func TestCouncilScoping(t *testing.T) {
	st := testStore(t)
	addRegion(t, st)
	h := New(st, Options{UI: testUI}).Handler()
	decode := func(path string, v any) {
		t.Helper()
		w := get(t, h, http.MethodGet, path)
		if w.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body)
		}
		if err := json.Unmarshal(w.Body.Bytes(), v); err != nil {
			t.Fatal(err)
		}
	}

	var cs struct{ Councils []councilJSON }
	decode("/api/councils", &cs)
	if len(cs.Councils) != 2 || cs.Councils[0].Slug != "council" || cs.Councils[1].Slug != "region-council" ||
		len(cs.Councils[1].Adapters) != 1 || cs.Councils[1].Adapters[0] != "region" {
		t.Fatalf("councils = %+v", cs.Councils)
	}

	var people councilorListJSON
	decode("/api/councilors?council=region-council", &people)
	if len(people.Councilors) != 1 || people.Councilors[0].Name != "Ria Region" || people.Councilors[0].Memberships[0].BodySlug != "region-council" {
		t.Errorf("region councilors = %+v", people.Councilors)
	}
	decode("/api/councilors", &people)
	if len(people.Councilors) != 2 {
		t.Errorf("all councilors = %d, want 2", len(people.Councilors))
	}

	var ins insightsJSON
	decode("/api/insights?council=council", &ins)
	if len(ins.Members) != 1 || ins.Members[0].Name != "Pat Green" || ins.RollCalls != 2 {
		t.Errorf("city insights: %d members, %d roll calls", len(ins.Members), ins.RollCalls)
	}

	var docs documentListJSON
	decode("/api/documents?council=region-council", &docs)
	if len(docs.Documents) != 1 || docs.Documents[0].Number != "RES 26-1" || docs.Documents[0].Council != "region-council" {
		t.Errorf("region documents = %+v", docs.Documents)
	}
	var ms meetingListJSON
	decode("/api/meetings?council=council", &ms)
	if len(ms.Meetings) != 1 || ms.Meetings[0].BodySlug != "council" || ms.Meetings[0].Council != "council" || len(ms.Bodies) != 1 {
		t.Errorf("city meetings = %+v", ms.Meetings)
	}
	var cov coverageJSON
	decode("/api/coverage?council=region-council", &cov)
	if cov.Documents != 1 {
		t.Errorf("region coverage documents = %d", cov.Documents)
	}

	if w := get(t, h, http.MethodGet, "/api/documents?council=atlantis"); w.Code != http.StatusBadRequest {
		t.Errorf("unknown council: %d", w.Code)
	}
}
