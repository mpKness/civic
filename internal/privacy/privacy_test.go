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
