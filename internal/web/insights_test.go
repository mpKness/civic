package web

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/mpKness/civic/internal/model"
	"github.com/mpKness/civic/internal/store"
)

func TestBuildInsights(t *testing.T) {
	m := func(id model.ID, name, district string) store.Member {
		return store.Member{Person: model.Person{ID: id, DisplayName: name}, Slug: store.Slug(name),
			Memberships: []store.MembershipInfo{{Membership: model.Membership{Role: "councilor", District: district}}}}
	}
	members := councilOrder([]store.Member{m(9, "Mia Mayor", ""), m(2, "Bo Two", "2"), m(1, "Al One", "1"), m(3, "Cy Three", "1")})
	if members[0].Person.ID != 1 || members[1].Person.ID != 3 || members[3].Person.ID != 9 {
		t.Fatalf("order = %v", members)
	}
	v := func(rc, p model.ID, val model.VoteValue) store.RollCallVote {
		return store.RollCallVote{RollCallID: rc, PersonID: p, Value: val}
	}
	votes := []store.RollCallVote{
		// 1: unanimous yes, Cy absent
		v(1, 1, model.VoteYes), v(1, 2, model.VoteYes), v(1, 3, model.VoteAbsent),
		// 2: split 2-1, Bo in the minority; an unmatched name also votes yes
		v(2, 0, model.VoteYes), v(2, 1, model.VoteYes), v(2, 2, model.VoteNo), v(2, 3, model.VoteYes),
		// 3: split, tied 1-1
		v(3, 1, model.VoteNo), v(3, 2, model.VoteYes),
	}
	docs := []store.IntroducedDocument{
		{Number: "1", Status: model.StatusPassed, AmendedByBody: true, IntroducedBy: "Councilor Al One; Councilor Bo Two"},
		{Number: "2", Status: model.StatusFailed, IntroducedBy: "Auditor Ann Ledger; Councilor Bo Two"},
		{Number: "3", Status: model.StatusWithdrawn, IntroducedBy: "Councilor Bo Two"},
		{Number: "4", Status: model.StatusPlacedFile, IntroducedBy: "Councilor Al One"},
	}
	got := buildInsights(members, votes, docs)
	if got.RollCalls != 3 || got.SplitRollCalls != 2 {
		t.Errorf("roll calls = %d, split = %d", got.RollCalls, got.SplitRollCalls)
	}
	al, bo, cy := got.Members[0], got.Members[2], got.Members[1]
	if al.Yes != 2 || al.No != 1 || al.RollCalls != 3 || cy.Other != 1 || cy.RollCalls != 2 {
		t.Errorf("counts: al %+v cy %+v", al, cy)
	}
	// Only roll call 2 is split and untied.
	if al.MajorityOf != 1 || al.WithMajority != 1 || bo.MajorityOf != 1 || bo.WithMajority != 0 {
		t.Errorf("majority: al %+v bo %+v", al, bo)
	}
	// Al (0) and Bo (2): agreed in 1, disagreed in 2 and 3.
	if a := got.Alignment.All[0][2]; a != [2]int{1, 3} {
		t.Errorf("all al-bo = %v", a)
	}
	if a := got.Alignment.Split[0][2]; a != [2]int{0, 2} {
		t.Errorf("split al-bo = %v", a)
	}
	if got.Alignment.All[0][2] != got.Alignment.All[2][0] || got.Alignment.All[0][0] != [2]int{} {
		t.Errorf("grid not symmetric or diagonal set: %v", got.Alignment.All)
	}
	if a := got.Alignment.Split[0][1]; a != [2]int{1, 1} {
		t.Errorf("split al-cy = %v", a)
	}
	if sp := al.Sponsorship; sp != (sponsorshipJSON{Lead: 2, Passed: 1, Amended: 1, OnFile: 1}) {
		t.Errorf("al sponsorship = %+v", sp)
	}
	// Bo is second on doc 2: the Auditor is named first.
	if sp := bo.Sponsorship; sp != (sponsorshipJSON{Lead: 1, Co: 2, Passed: 1, Amended: 1, Failed: 1, Other: 1}) {
		t.Errorf("bo sponsorship = %+v", sp)
	}
	if len(got.UnmatchedSponsors) != 1 || got.UnmatchedSponsors[0] != "Auditor Ann Ledger" {
		t.Errorf("unmatched = %v", got.UnmatchedSponsors)
	}
}

func TestInsightsAndSponsoredAPI(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	id, err := st.DocumentIDByExternal(ctx, "test", "2026-1")
	if err != nil {
		t.Fatal(err)
	}
	d, err := st.LoadDocument(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	d.Document.IntroducedByText = "Councilor Pat Green; Auditor Ann Ledger"
	if err := st.SaveDocument(ctx, d); err != nil {
		t.Fatal(err)
	}
	h := New(st, Options{UI: testUI}).Handler()

	w := get(t, h, "GET", "/api/insights")
	var in insightsJSON
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &in) != nil {
		t.Fatalf("insights: %d %s", w.Code, w.Body)
	}
	if len(in.Members) != 1 || in.Members[0].Slug != "pat-green" || in.Members[0].Sponsorship.Lead != 1 || in.RollCalls != 2 || in.SplitRollCalls != 1 {
		t.Errorf("insights = %+v", in)
	}
	if w := get(t, h, "GET", "/api/insights?since=2026-12-01"); w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &in) != nil || in.RollCalls != 0 || in.Members[0].Sponsorship.Lead != 0 {
		t.Errorf("filtered insights: %d %s", w.Code, w.Body)
	}
	if w := get(t, h, "GET", "/api/insights?since=nope"); w.Code != 400 {
		t.Errorf("bad since: %d", w.Code)
	}

	var c councilorJSON
	w = get(t, h, "GET", "/api/councilors/pat-green")
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &c) != nil {
		t.Fatalf("councilor: %d %s", w.Code, w.Body)
	}
	if len(c.Sponsored) != 1 || !c.Sponsored[0].Lead || c.Sponsored[0].Document != "2026-1" || c.Sponsored[0].FirstHeard != "2026-11-12" ||
		len(c.Sponsored[0].With) != 1 || c.Sponsored[0].With[0] != (sponsorRefJSON{Name: "Auditor Ann Ledger"}) {
		t.Errorf("sponsored = %+v", c.Sponsored)
	}
}
