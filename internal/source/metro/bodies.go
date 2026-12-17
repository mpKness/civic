package metro

import (
	_ "embed"
	"encoding/json"
	"regexp"
	"strings"

	"github.com/mpKness/civic/internal/source"
)

// roster.json lists Metro councilors since 2016 with their districts. The
// president is elected region-wide. Vote lists name people in full, without
// accents ("Juan Carlos Gonzalez"), so those spellings are aliases. Update it
// when membership changes; unmatched names are reported, never guessed.
//
//go:embed roster.json
var rosterJSON []byte

var roster = func() []source.RosterEntry {
	var r []source.RosterEntry
	if err := json.Unmarshal(rosterJSON, &r); err != nil {
		panic("metro: roster.json: " + err.Error())
	}
	return r
}()

// Roster implements source.Rostered.
func (*Adapter) Roster() ([]source.RosterEntry, error) { return roster, nil }

// canonicalName maps a spelling the API uses to the roster's display name, so
// sponsor lists match people; unknown names pass through unchanged.
func canonicalName(name string) string {
	name = strings.Join(strings.Fields(name), " ")
	for _, e := range roster {
		for _, a := range e.Aliases {
			if strings.EqualFold(a, name) {
				return e.Name
			}
		}
	}
	return name
}

var nonSlug = regexp.MustCompile(`[^a-z0-9]+`)

// ResolveBody implements source.BodyResolver. Council meetings and work
// sessions are both the Metro Council; other bodies keep their names.
func (*Adapter) ResolveBody(name string) source.BodySpec {
	switch name {
	case "Council meeting", "Council work session", CouncilName:
		return source.BodySpec{Slug: "metro-council", Name: CouncilName, Kind: "council"}
	}
	spec := source.BodySpec{Name: name, Slug: "metro-" + strings.Trim(nonSlug.ReplaceAllString(strings.ToLower(name), "-"), "-")}
	if strings.Contains(strings.ToLower(name), "committee") {
		spec.Kind = "committee"
	}
	return spec
}
