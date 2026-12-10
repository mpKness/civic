package store

import (
	"testing"

	"github.com/mpKness/civic/internal/model"
)

func TestSponsors(t *testing.T) {
	members := []Member{
		{Person: model.Person{ID: 1, DisplayName: "Pat Green"}},
		{Person: model.Person{ID: 2, DisplayName: "Lee  Gray"}},
		{Person: model.Person{ID: 3, DisplayName: "Sam Ash"}},
		{Person: model.Person{ID: 4, DisplayName: "Sam Ash"}}, // two people, one name
	}
	got := Sponsors("Council President Lee Gray; Councilor Pat Green;; Auditor Ann Ledger; Green; Councilor Sam Ash", members)
	want := []Sponsor{
		{"Council President Lee Gray", 2},
		{"Councilor Pat Green", 1},
		{"Auditor Ann Ledger", 0},
		{"Green", 0}, // surnames alone never match
		{"Councilor Sam Ash", 0},
	}
	if len(got) != len(want) {
		t.Fatalf("Sponsors = %+v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("Sponsors[%d] = %+v, want %+v", i, got[i], want[i])
		}
	}
	if got := Sponsors("Mayor Pat Green", members); len(got) != 1 || got[0].PersonID != 1 {
		t.Errorf("mayor = %+v", got)
	}
}
