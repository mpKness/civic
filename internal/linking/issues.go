package linking

import (
	"context"
	"sort"
	"strings"

	"github.com/mpKness/civic/internal/model"
	"github.com/mpKness/civic/internal/store"
)

// Issue suggestions group documents joined by strong links:
//   - links a person approved, of any type but cites (a citation of an old
//     ordinance is background, and would chain unrelated documents);
//   - related suggestions that rest on the titles (shared distinctive
//     words), not only on shared procedure such as a notice code section.
//
// A connected group of 2 to MaxIssueSize documents becomes a suggested
// issue. If part of the group already belongs to an approved issue, the
// rest are suggested as additions to it instead. Rejected groups and
// rejected additions are not suggested again. Issues also get additions
// from the searches they watch (see searches.go).

const (
	MaxIssueSize   = 10
	minIssueScore  = 3.5
	minIssueTitle  = 1.0
	maxEvidenceLen = 3
)

func suggestIssues(ctx context.Context, st *store.Store, docs []store.DocFeatures, rel []Pair, res *Result) error {
	state, err := st.LoadIssueState(ctx)
	if err != nil {
		return err
	}
	decided, err := st.Links(ctx, store.LinkFilter{})
	if err != nil {
		return err
	}
	byID := map[model.ID]store.DocFeatures{}
	for _, d := range docs {
		byID[d.ID] = d
	}
	type edge struct {
		a, b     model.ID
		evidence string
	}
	var edges []edge
	rejected := map[[2]model.ID]bool{}
	for _, l := range decided {
		if !l.Stored {
			continue
		}
		key := pairKey(l.From, l.To)
		switch {
		case l.Status == store.LinkRejected:
			rejected[key] = true
		case l.Status == store.LinkApproved && l.Kind != "cites":
			edges = append(edges, edge{key[0], key[1], l.Kind + " (approved)"})
		}
	}
	for _, p := range rel {
		if p.Score >= minIssueScore && p.Title >= minIssueTitle && !rejected[pairKey(p.A, p.B)] {
			edges = append(edges, edge{p.A, p.B, p.Evidence})
		}
	}

	// Union-find over the edges.
	parent := map[model.ID]model.ID{}
	var find func(model.ID) model.ID
	find = func(x model.ID) model.ID {
		if p, ok := parent[x]; ok && p != x {
			parent[x] = find(p)
			return parent[x]
		}
		parent[x] = x
		return x
	}
	for _, e := range edges {
		ra, rb := find(e.a), find(e.b)
		if ra != rb {
			parent[ra] = rb
		}
	}
	groups := map[model.ID][]model.ID{}
	for x := range parent {
		r := find(x)
		groups[r] = append(groups[r], x)
	}
	evidence := map[model.ID][]string{}
	for _, e := range edges {
		r := find(e.a)
		evidence[r] = append(evidence[r], byID[e.a].ExternalID+" and "+byID[e.b].ExternalID+": "+e.evidence)
	}

	memberOf := map[model.ID][]model.ID{} // document -> approved issues
	for issue, ds := range state.Approved {
		for _, d := range ds {
			memberOf[d] = append(memberOf[d], issue)
		}
	}

	var issues []store.IssueSuggestion
	var members []store.MemberSuggestion
	for root, g := range groups {
		if len(g) < 2 || len(g) > MaxIssueSize {
			continue
		}
		sort.Slice(g, func(i, j int) bool { return g[i] < g[j] })
		ev := strings.Join(head(evidence[root], maxEvidenceLen), "\n")

		// Overlap with approved issues: suggest the rest as additions.
		overlap := map[model.ID]int{}
		for _, d := range g {
			for _, is := range memberOf[d] {
				overlap[is]++
			}
		}
		if len(overlap) > 0 {
			best := model.ID(0)
			for is, n := range overlap {
				if best == 0 || n > overlap[best] || (n == overlap[best] && is < best) {
					best = is
				}
			}
			in := map[model.ID]bool{}
			for _, d := range state.Approved[best] {
				in[d] = true
			}
			for _, d := range g {
				if !in[d] && !state.RejectedMembers[[2]model.ID{best, d}] {
					members = append(members, store.MemberSuggestion{IssueID: best, DocumentID: d, Evidence: ev})
				}
			}
			continue
		}
		if state.RejectedSignatures[store.Signature(g)] {
			continue
		}
		var titles []string
		for _, d := range g {
			titles = append(titles, byID[d].Title)
		}
		issues = append(issues, store.IssueSuggestion{Title: IssueTitle(titles), Documents: g, Evidence: ev})
	}
	found, err := searchSuggestions(ctx, st, state, 0)
	if err != nil {
		return err
	}
	members = addSearchSuggestions(members, found)
	sort.Slice(issues, func(i, j int) bool { return issues[i].Documents[0] < issues[j].Documents[0] })
	res.Issues, res.IssueMembers = len(issues), len(members)
	res.IssuesAdded, res.IssuesRemoved, err = st.SyncIssueSuggestions(ctx, issues, members)
	return err
}

func pairKey(a, b model.ID) [2]model.ID {
	if b < a {
		a, b = b, a
	}
	return [2]model.ID{a, b}
}

// IssueTitle proposes a title for a group of documents: the longest run of
// words all their titles share ("Critical Energy Infrastructure Hub"),
// trimmed of filler words at either end; failing that, the shortest title.
func IssueTitle(titles []string) string {
	if len(titles) == 0 {
		return "Untitled issue"
	}
	words := func(t string) []string {
		return strings.FieldsFunc(t, func(r rune) bool {
			return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '\'' || r == '&')
		})
	}
	first := words(titles[0])
	contains := func(t []string, run []string) bool {
		for i := 0; i+len(run) <= len(t); i++ {
			ok := true
			for k := range run {
				if !strings.EqualFold(t[i+k], run[k]) {
					ok = false
					break
				}
			}
			if ok {
				return true
			}
		}
		return false
	}
	others := make([][]string, 0, len(titles)-1)
	for _, t := range titles[1:] {
		others = append(others, words(t))
	}
	shared := func(run []string) bool {
		for _, o := range others {
			if !contains(o, run) {
				return false
			}
		}
		return true
	}
	good := func(run []string) bool { return len(run) >= 2 || (len(run) == 1 && len(run[0]) >= 6) }
	// Prefer the longest shared name ("Critical Energy Infrastructure Hub",
	// "Bureau of Transportation"): capitalized words, with short joining
	// words allowed inside.
	var best []string
	for i := range first {
		for j := i + 1; j <= len(first) && properName(first[i:j]); j++ {
			run := trimFiller(first[i:j])
			if len(run) > len(best) && shared(run) && properName(run) {
				best = run
			}
		}
	}
	if len(best) >= 2 {
		return strings.Join(best, " ")
	}
	// Otherwise the earliest shared phrase, at most six words.
	for i := range first {
		for j := min(len(first), i+6); j > i; j-- {
			if run := trimFiller(first[i:j]); good(run) && shared(run) {
				t := strings.Join(run, " ")
				return strings.ToUpper(t[:1]) + t[1:]
			}
		}
	}
	shortest := titles[0]
	for _, t := range titles[1:] {
		if len(t) < len(shortest) {
			shortest = t
		}
	}
	return strings.TrimLeft(shortest, "*​ ")
}

var filler = map[string]bool{}

func init() {
	for _, w := range strings.Fields(`the a an of to and for in on with by from at as or into amend add adopt authorize approve
		appoint establish update accept ratify pay create extend adjust support portland city code chapter section title`) {
		filler[w] = true
	}
}

var joiners = map[string]bool{"of": true, "and": true, "the": true, "&": true, "for": true, "on": true}

// properName reports whether every word is capitalized or a short joining
// word, and the run doesn't start or end with a joining word.
func properName(run []string) bool {
	for _, w := range run {
		if !joiners[strings.ToLower(w)] && !(w[0] >= 'A' && w[0] <= 'Z') {
			return false
		}
	}
	return true
}

func trimFiller(run []string) []string {
	for len(run) > 0 && filler[strings.ToLower(run[0])] {
		run = run[1:]
	}
	for len(run) > 0 && filler[strings.ToLower(run[len(run)-1])] {
		run = run[:len(run)-1]
	}
	return run
}
