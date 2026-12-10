package privacy

import (
	"sort"

	"github.com/mpKness/civic/internal/model"
)

// Entry is one shown submitter with a position, and how many entries it
// covers (the same organization often submits several times).
type Entry struct {
	Name     string
	Position string
	Count    int
}

// Groups is testimony arranged for public display: named submitters
// (organizations and officials), individuals who named a group (only the
// group is shown), and the remaining individuals as counts only.
type Groups struct {
	Named        []Entry
	Affiliated   []Entry // Name is the group the individual named
	Private      []Entry // Name is empty; one entry per position
	PrivateTotal int
}

// NoPosition labels testimony without a stated position.
const NoPosition = "No position given"

// Group arranges testimony through policy p.
func Group(ts []model.Testimony, p Policy) Groups {
	var g Groups
	named, affiliated, private := map[[2]string]int{}, map[[2]string]int{}, map[string]int{}
	var namedOrder, affOrder [][2]string
	for _, t := range ts {
		pos := t.PositionRaw
		if pos == "" {
			pos = NoPosition
		}
		name, shown := p.DisplayName(t)
		switch {
		case shown:
			k := [2]string{name, pos}
			if named[k] == 0 {
				namedOrder = append(namedOrder, k)
			}
			named[k]++
		case t.Organization != "":
			k := [2]string{t.Organization, pos}
			if affiliated[k] == 0 {
				affOrder = append(affOrder, k)
			}
			affiliated[k]++
		default:
			private[pos]++
			g.PrivateTotal++
		}
	}
	for _, k := range namedOrder {
		g.Named = append(g.Named, Entry{Name: k[0], Position: k[1], Count: named[k]})
	}
	for _, k := range affOrder {
		g.Affiliated = append(g.Affiliated, Entry{Name: k[0], Position: k[1], Count: affiliated[k]})
	}
	byName := func(es []Entry) {
		sort.SliceStable(es, func(i, j int) bool { return es[i].Name < es[j].Name })
	}
	byName(g.Named)
	byName(g.Affiliated)
	for pos, n := range private {
		g.Private = append(g.Private, Entry{Position: pos, Count: n})
	}
	sort.Slice(g.Private, func(i, j int) bool {
		if g.Private[i].Count != g.Private[j].Count {
			return g.Private[i].Count > g.Private[j].Count
		}
		return g.Private[i].Position < g.Private[j].Position
	})
	return g
}
