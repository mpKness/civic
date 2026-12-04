package privacy

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/mpKness/civic/internal/model"
)

func TestClassify(t *testing.T) {
	c, err := NewClassifier("")
	if err != nil {
		t.Fatal(err)
	}
	// Shaped like entries in Portland's testimony listings. Organization names
	// are real; every person's name is made up.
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
		{"Ana Lorne, Holcombe Shop", ind, "Individual (Holcombe Shop)"},
		{"BlueGreen Alliance", org, "BlueGreen Alliance"},
		// Person with an organization: only the organization is shown.
		{"Dr. Mara Quill, 350PDX", ind, "Individual (350PDX)"},
		{"Tess Varga, Innovative Housing, Inc.", ind, "Individual (Innovative Housing, Inc.)"},
		{"Rafiq Osei - Self Enhancement, Inc.", ind, "Individual (Self Enhancement, Inc.)"},
		{"Owen Hale, Kira Lund, Dev Amberly - Pacific University", ind, "Individual (Pacific University)"},
		{"Nora Fenwick, XRPDX", ind, "Individual (XRPDX)"},
		{"Jane Doe (Sierra Club)", ind, "Individual (Sierra Club)"},
		{"Paul Brandt & Ray Stone - Stone Brandt Companies", ind, "Individual (Stone Brandt Companies)"},
		{"Ear Trumpet Labs/ Hugo Marsh", ind, "Individual (Ear Trumpet Labs)"},
		{"Wren Tolliver- flying fish company llc", ind, "Individual (flying fish company llc)"},
		{"jane doe, Acme LLC", ind, "Individual (Acme LLC)"},
		{"Iris Knight, LCSW", ind, "Individual"},
		{"Theo Marchand, CPA", ind, "Individual"},
		// Individuals: withheld.
		{"Laura Fennimore", ind, "Individual"},
		{"John Wesley Abernathy", ind, "Individual"},
		{"Darnell Jones, jr", ind, "Individual"},
		{"Anonymous", ind, "Individual"},
		{"JANE DOE", ind, "Individual"},
		{"Ellen Church", ind, "Individual"},
		{"Sunrise Reed", ind, "Individual"},
		{"", ind, "Individual"},
		// "Person, Two Capitalized Words" could be two people, so it is withheld...
		{"Jane Doe, John Roe", ind, "Individual"},
		// Overrides.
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
	os.WriteFile(path, []byte(`[{"name":"Pat Example","kind":"official","note":"state rep"}]`), 0o644)
	c, err := NewClassifier(path)
	if err != nil {
		t.Fatal(err)
	}
	if cl := c.Classify("Pat Example"); cl.Kind != model.SubmitterOfficial || cl.By != "override" {
		t.Errorf("got %+v", cl)
	}
	os.WriteFile(path, []byte(`[{"name":"X","kind":"person"}]`), 0o644)
	if _, err := NewClassifier(path); err == nil {
		t.Error("bad kind accepted")
	}
	// Matched by hash, so a shared file need not contain the name.
	os.WriteFile(path, []byte(`[{"sha256":"`+NameHash("Pat  Example, Garden Club")+`","kind":"individual","organization":"Garden Club"}]`), 0o644)
	c, err = NewClassifier(path)
	if err != nil {
		t.Fatal(err)
	}
	if cl := c.Classify("pat example, garden club"); cl.Kind != model.SubmitterIndividual || cl.By != "override" || cl.Organization != "Garden Club" {
		t.Errorf("hashed override: got %+v", cl)
	}
	os.WriteFile(path, []byte(`[{"kind":"individual"}]`), 0o644)
	if _, err := NewClassifier(path); err == nil {
		t.Error("override with neither name nor sha256 accepted")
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
