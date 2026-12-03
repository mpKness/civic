package ingest

import (
	"context"
	"sort"
	"strings"

	"github.com/mpKness/civic/internal/model"
	"github.com/mpKness/civic/internal/source"
)

// resolve fills body and person IDs in g. Names are matched against the
// aliases of the event's body (falling back to its parent body, since a
// committee of the whole uses the council's names), valid on the event date.
// A name that matches no one, or more than one person, stays unresolved:
// civic never guesses who someone is.
func (in *Ingester) resolve(ctx context.Context, a source.Adapter, st *adapterState, g *model.DocumentGraph) ([]string, error) {
	var unresolved []string
	seen := map[string]bool{}
	miss := func(name string, on model.Date, body string) {
		key := name + " @ " + body
		if name != "" && !seen[key] {
			seen[key] = true
			unresolved = append(unresolved, key+" ("+on.String()+")")
		}
	}

	for i := range g.Events {
		eg := &g.Events[i]
		if eg.BodyName == "" {
			continue
		}
		b, err := in.body(ctx, a, st, eg.BodyName)
		if err != nil {
			return nil, err
		}
		eg.Event.BodyID = b.ID
		if eg.Meeting != nil {
			eg.Meeting.BodyID = b.ID
		}
		on := eg.Event.OccurredOn
		lookup := func(name string) model.ID {
			id, err := in.lookupPerson(ctx, b, name, on)
			if err != nil || id == 0 {
				miss(name, on, b.Name)
				return 0
			}
			return id
		}
		for j := range eg.Motions {
			m := &eg.Motions[j]
			if m.MoverNameRaw != "" {
				m.MoverPersonID = lookup(m.MoverNameRaw)
			}
			if m.SeconderNameRaw != "" {
				m.SeconderPersonID = lookup(m.SeconderNameRaw)
			}
		}
		for j := range eg.RollCalls {
			for k := range eg.RollCalls[j].Votes {
				v := &eg.RollCalls[j].Votes[k]
				v.PersonID = lookup(v.NameRaw)
			}
		}
	}

	// "Introduced by" is resolved only when it names exactly one person.
	if intro := g.Document.IntroducedByText; intro != "" && !strings.Contains(intro, ";") {
		if council, ok := st.bodies[firstBodyName(g)]; ok {
			if id, err := in.lookupPerson(ctx, council, intro, g.Document.FinalActionDate); err == nil {
				g.Document.IntroducedByPersonID = id
			}
		}
	}
	sort.Strings(unresolved)
	return unresolved, nil
}

func firstBodyName(g *model.DocumentGraph) string {
	for _, e := range g.Events {
		if e.BodyName != "" {
			return e.BodyName
		}
	}
	return ""
}

// lookupPerson returns the one person whose alias on body (or its parent)
// equals name on date on, or 0.
func (in *Ingester) lookupPerson(ctx context.Context, b model.Body, name string, on model.Date) (model.ID, error) {
	for _, bodyID := range []model.ID{b.ID, b.ParentID} {
		if bodyID == 0 {
			continue
		}
		aliases, err := in.aliases(ctx, bodyID)
		if err != nil {
			return 0, err
		}
		match := map[model.ID]bool{}
		for _, al := range aliases {
			if !strings.EqualFold(al.Alias, name) {
				continue
			}
			if !on.IsZero() && ((!al.ValidFrom.IsZero() && on.Before(al.ValidFrom)) || (!al.ValidTo.IsZero() && al.ValidTo.Before(on))) {
				continue
			}
			match[al.PersonID] = true
		}
		if len(match) == 1 {
			for id := range match {
				return id, nil
			}
		}
		if len(match) > 1 {
			return 0, nil // ambiguous
		}
	}
	return 0, nil
}

func (in *Ingester) aliases(ctx context.Context, bodyID model.ID) ([]model.PersonAlias, error) {
	if al, ok := in.aliasCache[bodyID]; ok {
		return al, nil
	}
	al, err := in.Store.Aliases(ctx, bodyID)
	if err != nil {
		return nil, err
	}
	in.aliasCache[bodyID] = al
	return al, nil
}
