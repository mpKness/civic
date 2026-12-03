package portland

import (
	_ "embed"
	"encoding/json"
	"regexp"
	"strings"

	"github.com/mpKness/civic/internal/source"
)

// CouncilName is how the site names the full council.
const CouncilName = "City Council"

// roster.json lists officials since the council expanded to 12 members in
// January 2025, with the surnames the site uses in vote lists. Update it
// when membership changes; unmatched names are reported, never guessed.
//
//go:embed roster.json
var rosterJSON []byte

// Roster implements source.Rostered.
func (*Adapter) Roster() ([]source.RosterEntry, error) {
	var r []source.RosterEntry
	err := json.Unmarshal(rosterJSON, &r)
	return r, err
}

var nonSlug = regexp.MustCompile(`[^a-z0-9]+`)

// ResolveBody implements source.BodyResolver.
func (*Adapter) ResolveBody(name string) source.BodySpec {
	spec := source.BodySpec{Name: name, Slug: strings.Trim(nonSlug.ReplaceAllString(strings.ToLower(name), "-"), "-")}
	switch {
	case name == CouncilName:
		spec.Kind = "council"
	case strings.Contains(strings.ToLower(name), "committee"):
		spec.Kind = "committee"
		spec.ParentName = CouncilName
	}
	return spec
}
