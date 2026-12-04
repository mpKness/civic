package privacy

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/mpKness/civic/internal/model"
)

func TestClassifyRealNames(t *testing.T) {
	c, err := NewClassifier("")
	if err != nil {
		t.Fatal(err)
	}
	ind, org := model.SubmitterIndividual, model.SubmitterOrganization
	cases := []struct {
		name    string
		kind    model.SubmitterKind
		display string // what privacy.Default shows
	}{
		// Organizations: shown.
		{"ACLU of Oregon", org, "ACLU of Oregon"},
		{"Port of Portland", org, "Port of Portland"},
		{"East Columbia Neighborhood Association", org, "East Columbia Neighborhood Association"},
		{"North Coast States Regional Council of Carpenters", org, "North Coast States Regional Council of Carpenters"},
		{"Legacy Health, Oregon Health & Science University, Providence Health & Services Oregon", org, "Legacy Health, Oregon Health & Science University, Providence Health & Services Oregon"},
		{"Portland Metropolitan Association of Realtors®", org, "Portland Metropolitan Association of Realtors®"},
		{"Housing Oregon", org, "Housing Oregon"},
		{"Portland Community College", org, "Portland Community College"},
		{"Central City Concern", org, "Central City Concern"},
		{"Emily Ausman, Holcombe Shop", ind, "Individual (Holcombe Shop)"},
		{"BlueGreen Alliance", org, "BlueGreen Alliance"},
		// Person with an organization: only the organization is shown.
		{"Dr. Cherice Bock, 350PDX", ind, "Individual (350PDX)"},
		{"Sarah Stevenson, Innovative Housing, Inc.", ind, "Individual (Innovative Housing, Inc.)"},
		{"Sahaan McKelvey - Self Enhancement, Inc.", ind, "Individual (Self Enhancement, Inc.)"},
		{"Matthew Tietjen, Kellen McCommons, Daniel Kaplan - Pacific University", ind, "Individual (Pacific University)"},
		{"Diana Meisenhelter, XRPDX", ind, "Individual (XRPDX)"},
		{"Jane Doe (Sierra Club)", ind, "Individual (Sierra Club)"},
		{"Peter Andrews & Jim Mark - Melvin Mark Companies", ind, "Individual (Melvin Mark Companies)"},
		{"Ear Trumpet Labs/ Philip Graham", ind, "Individual (Ear Trumpet Labs)"},
		{"Lyf Gildersleeve- flying fish company llc", ind, "Individual (flying fish company llc)"},
		{"jane doe, Acme LLC", ind, "Individual (Acme LLC)"},
		{"Gabrielle Knight, LCSW", ind, "Individual"},
		{"Benjamin Hebert, CPA", ind, "Individual"},
		// Individuals: withheld.
		{"Laura Feldman", ind, "Individual"},
		{"John Wesley Pimentel", ind, "Individual"},
		{"Shanika Jones, jr", ind, "Individual"},
		{"Anonymous", ind, "Individual"},
		{"JANE DOE", ind, "Individual"},
		{"Ellen Church", ind, "Individual"},
		{"Sunrise Reed", ind, "Individual"},
		{"", ind, "Individual"},
		// "Person, Two Capitalized Words" could be two people, so it is withheld...
		{"Jane Doe, John Roe", ind, "Individual"},
		// Overrides.
		{"Joseph Cortright, City Observatory", ind, "Individual (City Observatory)"},
		{"Peggy Shannon, Arbor Lodge", ind, "Individual"},
		{"meldel  llc", org, "meldel llc"},
	}
	for _, tc := range cases {
		tm := model.Testimony{SubmitterName: tc.name}
		cl := c.Apply(&tm)
		got, _ := Default{}.DisplayName(tm)
		if tm.SubmitterKind != tc.kind || got != tc.display {
			t.Errorf("%q: kind %q display %q (rule %s/%s), want %q %q", tc.name, tm.SubmitterKind, got, cl.By, cl.Rule, tc.kind, tc.display)
		}
		if tm.SubmitterName != tc.name {
			t.Errorf("%q: submitter name changed to %q", tc.name, tm.SubmitterName)
		}
	}
}

func TestOverridesFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "o.json")
	os.WriteFile(path, []byte(`[{"name":"Laura Feldman","kind":"official","note":"state rep"}]`), 0o644)
	c, err := NewClassifier(path)
	if err != nil {
		t.Fatal(err)
	}
	if cl := c.Classify("Laura Feldman"); cl.Kind != model.SubmitterOfficial || cl.By != "override" {
		t.Errorf("got %+v", cl)
	}
	os.WriteFile(path, []byte(`[{"name":"X","kind":"person"}]`), 0o644)
	if _, err := NewClassifier(path); err == nil {
		t.Error("bad kind accepted")
	}
	if _, err := NewClassifier(filepath.Join(t.TempDir(), "missing.json")); err != nil {
		t.Errorf("missing file should be ignored: %v", err)
	}
}

func TestSourceKindKept(t *testing.T) {
	c, _ := NewClassifier("")
	tm := model.Testimony{SubmitterName: "Acme Inc", SubmitterKind: model.SubmitterIndividual}
	c.Apply(&tm)
	if tm.SubmitterKind != model.SubmitterIndividual {
		t.Error("a kind stated by the source must not be overwritten by rules")
	}
}
