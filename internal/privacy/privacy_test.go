package privacy

import (
	"testing"

	"github.com/mpKness/civic/internal/model"
)

func TestDefault(t *testing.T) {
	p := Default{}
	cases := []struct {
		in    model.Testimony
		want  string
		shown bool
	}{
		{model.Testimony{SubmitterName: "Jane Q. Public"}, "Individual", false},
		{model.Testimony{SubmitterName: "Jane Q. Public", SubmitterKind: model.SubmitterIndividual}, "Individual", false},
		{model.Testimony{SubmitterName: "Jane Q. Public", Organization: "Neighbors United"}, "Individual (Neighbors United)", false},
		{model.Testimony{SubmitterName: "Pat Doe", Organization: "Acme Fuel", SubmitterKind: model.SubmitterOrganization}, "Acme Fuel", true},
		{model.Testimony{SubmitterName: "Sen. Someone", SubmitterKind: model.SubmitterOfficial}, "Sen. Someone", true},
	}
	for _, c := range cases {
		got, shown := p.DisplayName(c.in)
		if got != c.want || shown != c.shown {
			t.Errorf("%+v: got %q %v, want %q %v", c.in, got, shown, c.want, c.shown)
		}
	}
	if got, _ := (ShowAll{}).DisplayName(cases[2].in); got != "Jane Q. Public (Neighbors United)" {
		t.Errorf("ShowAll = %q", got)
	}
}

func TestGroup(t *testing.T) {
	ts := []model.Testimony{
		{SubmitterName: "Carpenters", Organization: "Carpenters", SubmitterKind: model.SubmitterOrganization, PositionRaw: "Support with changes"},
		{SubmitterName: "Carpenters", Organization: "Carpenters", SubmitterKind: model.SubmitterOrganization, PositionRaw: "Support with changes"},
		{SubmitterName: "Ann Lee, 350PDX", Organization: "350PDX", SubmitterKind: model.SubmitterIndividual, PositionRaw: "Support"},
		{SubmitterName: "Bo Dee", SubmitterKind: model.SubmitterIndividual, PositionRaw: "Oppose"},
		{SubmitterName: "Cy Eff", PositionRaw: ""},
		{SubmitterName: "Di Gee", SubmitterKind: model.SubmitterIndividual, PositionRaw: "Oppose"},
	}
	g := Group(ts, Default{})
	if len(g.Named) != 1 || g.Named[0] != (Entry{"Carpenters", "Support with changes", 2}) {
		t.Errorf("named = %+v", g.Named)
	}
	if len(g.Affiliated) != 1 || g.Affiliated[0] != (Entry{"350PDX", "Support", 1}) {
		t.Errorf("affiliated = %+v", g.Affiliated)
	}
	if g.PrivateTotal != 3 || len(g.Private) != 2 || g.Private[0] != (Entry{"", "Oppose", 2}) || g.Private[1] != (Entry{"", NoPosition, 1}) {
		t.Errorf("private = %+v total %d", g.Private, g.PrivateTotal)
	}
	for _, e := range append(append(g.Named, g.Affiliated...), g.Private...) {
		if e.Name == "Bo Dee" || e.Name == "Ann Lee, 350PDX" || e.Name == "Ann Lee" {
			t.Errorf("private name leaked: %+v", e)
		}
	}
	if all := Group(ts, ShowAll{}); all.PrivateTotal != 0 || len(all.Named) != 5 {
		t.Errorf("ShowAll groups = %+v", all)
	}
}
