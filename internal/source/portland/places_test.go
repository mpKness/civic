package portland

import (
	"testing"

	"github.com/mpKness/civic/internal/model"
)

func placeSet(ps []model.Place) map[string]model.Place {
	out := map[string]model.Place{}
	for _, p := range ps {
		out[p.Kind+" "+p.Value] = p
	}
	return out
}

func TestExtractPlaces(t *testing.T) {
	title := "Initiate foreclosure action on 2734–2738 NE Alberta St. for the collection of delinquent City liens"
	txt := `The property at 2734-2738 NE Alberta St. is in the Concordia neighborhood.
The project runs along Southeast Stark Street between SE 108th Avenue and SE 109th Ave.
Parcels R216764 and R216769 are part of the former Menlo Park Water Tower site in Hazelwood.
This supports the Northeast Neighborhood Housing Strategy and the North Pearl District Plan.
It was heard by the Council; District 2 councilors received the most messages. School District 1 is unrelated.
King County and Lents Town Center are mentioned. The Central Eastside and the Cully Tax Increment Finance District.
Homes on SE Woodstock Blvd are listed. The Reed College campus is nearby. This applies citywide.`
	ps := placeSet(extractPlaces(title, txt, 7))

	want := map[string]bool{
		"address 2734 NE Alberta St":                true, // first number of the range, abbreviated
		"street SE Stark St":                        false,
		"street SE 108th Ave":                       false,
		"street SE 109th Ave":                       false,
		"street SE Woodstock Blvd":                  false,
		"taxlot R216764":                            false,
		"taxlot R216769":                            false,
		"neighborhood Concordia":                    false, // ambiguous, but "neighborhood" is next to it
		"neighborhood Hazelwood":                    false,
		"neighborhood Lents":                        false,
		"area Central Eastside":                     false,
		"area Cully Tax Increment Finance District": false,
		"district 2":                                false,
		"citywide citywide":                         false,
	}
	for k, inTitle := range want {
		p, ok := ps[k]
		if !ok {
			t.Errorf("missing %q; got %v", k, placeKeys(ps))
			continue
		}
		if p.InTitle != inTitle {
			t.Errorf("%s: InTitle = %v, want %v", k, p.InTitle, inTitle)
		}
		if p.Context == "" || p.SourceRecordID != 7 {
			t.Errorf("%s: %+v", k, p)
		}
	}
	for _, bad := range []string{
		"street NE Alberta St",              // already an address
		"neighborhood King",                 // "King County", no neighborhood nearby
		"neighborhood Reed",                 // Reed College
		"neighborhood Woodstock",            // part of a street name
		"district 1",                        // a school district
		"street NE Neighborhood Housing St", // not a street
	} {
		if _, ok := ps[bad]; ok {
			t.Errorf("unexpected %q", bad)
		}
	}
	for k := range ps {
		if k == "street N Pearl District Pl" || k == "street NE Neighborhood Housing Strategy" {
			t.Errorf("unexpected %q", k)
		}
	}
}

func placeKeys(m map[string]model.Place) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	return out
}

func TestSkipPlaces(t *testing.T) {
	for _, c := range []struct {
		docType, title string
		skip           bool
	}{
		{"public_communication", "Public comment", true},
		{"resolution", "Appoint Pat Doe to the Noise Review Board", true},
		{"resolution", "\u200b*Reappoint member to the Cully TIF District committee", true},
		{"report", "Remove member from the East 205 TIF District committee", true},
		{"ordinance", "Initiate foreclosure action on 855 NE Church St", false},
	} {
		if got := skipPlaces(c.docType, c.title); got != c.skip {
			t.Errorf("skipPlaces(%q, %q) = %v", c.docType, c.title, got)
		}
	}
}

func TestPlacesFromFixture(t *testing.T) {
	g := parseFixture(t, "document-2026-312.html")
	ps := placeSet(g.Places)
	if p, ok := ps["area CEI Hub"]; !ok || !p.InTitle {
		t.Errorf("CEI Hub missing or not in title: %v", placeKeys(ps))
	}
}
