// Package linking suggests links between documents for a person to approve.
//
// Two kinds of suggestion:
//   - cites: a document's text names another document that is stored or
//     listed. References that match nothing are never turned into links;
//     they stay visible as unmatched.
//   - related: two documents look like parts of one effort (heard at the
//     same meetings, same bureau and sponsor, distinctive title words in
//     common, the same code chapters or citations). Companion ordinances
//     such as the two halves of a policy package rarely cite each other, so
//     this is the only way to find them.
//
// Nothing here is decided automatically: every suggestion waits for a
// person, and rejected ones are never suggested again (see store).
package linking

import (
	"context"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strings"

	"github.com/mpKness/civic/internal/model"
	"github.com/mpKness/civic/internal/store"
)

// Result summarizes one run.
type Result struct {
	Cites   int // reference suggestions made this run
	Related int // similarity suggestions made this run
	Added   int // new suggestions
	Removed int // earlier suggestions no longer made

	Issues        int // issue suggestions made this run
	IssueMembers  int // documents suggested for approved issues
	IssuesAdded   int
	IssuesRemoved int
}

// Suggest recomputes all suggestions and syncs them to the store.
func Suggest(ctx context.Context, st *store.Store) (Result, error) {
	docs, err := st.LinkInputs(ctx)
	if err != nil {
		return Result{}, err
	}
	ids, err := st.IdentifierIndex(ctx)
	if err != nil {
		return Result{}, err
	}
	listed, err := st.CatalogNumbers(ctx)
	if err != nil {
		return Result{}, err
	}
	var res Result
	boiler := Boilerplate(docs)
	links := citeSuggestions(docs, ids, listed, boiler)
	res.Cites = len(links)
	rel := RelatedPairs(docs, boiler)
	for _, p := range rel {
		links = append(links, store.Link{From: p.A, To: p.B, Kind: "related", Origin: "similar", Evidence: p.Evidence, Score: p.Score})
	}
	res.Related = len(rel)
	if res.Added, res.Removed, err = st.SyncSuggestions(ctx, links); err != nil {
		return res, err
	}
	if err := suggestIssues(ctx, st, docs, rel, &res); err != nil {
		return res, fmt.Errorf("issue suggestions: %w", err)
	}
	return res, nil
}

// documentKinds are reference kinds that name a document.
var documentKinds = map[string]bool{"ordinance": true, "resolution": true, "document": true}

// Boilerplate returns references made by so many documents that they say
// nothing about any one of them (Portland's impact statement rule,
// Resolution 37664, is on most ordinances): cited by at least 10 documents
// and at least 5% of all documents.
func Boilerplate(docs []store.DocFeatures) map[string]bool {
	count := map[string]int{}
	for _, d := range docs {
		seen := map[string]bool{}
		for _, r := range d.References {
			k := r.Kind + " " + r.Value
			if !seen[k] {
				seen[k] = true
				count[k]++
			}
		}
	}
	min := max(10, int(math.Ceil(0.05*float64(len(docs)))))
	out := map[string]bool{}
	for k, n := range count {
		if n >= min {
			out[k] = true
		}
	}
	return out
}

func citeSuggestions(docs []store.DocFeatures, ids map[string]model.ID, listed map[string]bool, boiler map[string]bool) []store.Link {
	var out []store.Link
	for _, d := range docs {
		seen := map[string]bool{}
		for _, r := range d.References {
			if !documentKinds[r.Kind] || boiler[r.Kind+" "+r.Value] {
				continue
			}
			l := store.Link{From: d.ID, Kind: "cites", Origin: "reference", Evidence: r.Context, Score: 1}
			switch to, ok := ids[r.Value]; {
			case ok && to != d.ID:
				l.To = to
			case ok:
				continue
			case listed[r.Value]:
				l.ToValue = r.Value
			default:
				continue // unmatched: shown as such, never guessed
			}
			key := fmt.Sprint(l.To, l.ToValue)
			if seen[key] {
				continue
			}
			seen[key] = true
			out = append(out, l)
		}
	}
	return out
}

// Pair is a suggested related pair (A < B).
type Pair struct {
	A, B     model.ID
	Score    float64
	Title    float64 // the title-similarity part of Score
	Evidence string
}

// MinRelatedScore is the score a pair needs to be suggested, and
// minTopical the part of it that must come from title, code or citations.
const (
	MinRelatedScore = 3.0
	minTopical      = 0.75
)

// RelatedPairs scores every pair of documents and returns those worth a
// person's look, best first. Signals:
//   - title similarity, weighting rare words more (IDF), so "Authorize
//     Bureau of Transportation to acquire" doesn't make every acquisition
//     look related: up to 4 points;
//   - City Code chapters or sections both cite (not whole titles): 1;
//   - documents both cite (not boilerplate): 2;
//   - heard at the same meetings: 1 per shared meeting, up to 2;
//   - same bureau: 0.5; same sponsor: 0.5.
//
// A pair also needs some topical signal (title, code or citation); being on
// the same agenda with the same sponsor is not enough.
func RelatedPairs(docs []store.DocFeatures, boiler map[string]bool) []Pair {
	idf := titleIDF(docs)
	display := map[string]string{} // stem -> a word as written
	for _, d := range docs {
		for _, w := range wordRE.FindAllString(strings.ToLower(d.Title+" "+d.ShortTitle), -1) {
			if st := stem(w); display[st] == "" || len(w) < len(display[st]) {
				display[st] = w
			}
		}
	}
	// Recurring agenda items ("Committee Chair updates") share a title
	// without being related; a title used by 3 or more documents earns no
	// title points.
	titleCount := map[string]int{}
	for _, d := range docs {
		titleCount[normTitle(d.Title)]++
	}
	type feat struct {
		words    map[string]float64
		norm     float64
		code     map[string]bool
		cites    map[string]bool
		meetings map[model.ID]bool
	}
	fs := make([]feat, len(docs))
	for i, d := range docs {
		f := feat{words: map[string]float64{}, code: map[string]bool{}, cites: map[string]bool{}, meetings: map[model.ID]bool{}}
		for w := range titleWords(d.Title + " " + d.ShortTitle) {
			f.words[w] = idf[w]
			f.norm += idf[w]
		}
		for _, r := range d.References {
			k := r.Kind + " " + r.Value
			switch {
			case boiler[k]:
			case r.Kind == "code" && !strings.HasPrefix(r.Value, "title "):
				f.code[r.Value] = true
			case documentKinds[r.Kind]:
				f.cites[r.Value] = true
			}
		}
		for _, m := range d.Meetings {
			f.meetings[m] = true
		}
		fs[i] = f
	}
	var out []Pair
	for i := range docs {
		for j := i + 1; j < len(docs); j++ {
			a, b := fs[i], fs[j]
			var shared []string
			var inter float64
			for w, v := range a.words {
				if _, ok := b.words[w]; ok {
					inter += v
					shared = append(shared, w)
				}
			}
			title := 0.0
			if union := a.norm + b.norm - inter; union > 0 {
				title = 4 * inter / union
			}
			if t := normTitle(docs[i].Title); t == normTitle(docs[j].Title) && titleCount[t] >= 3 {
				title, shared = 0, nil
			}
			code := intersect(a.code, b.code)
			cites := intersect(a.cites, b.cites)
			meetings := 0
			for m := range a.meetings {
				if b.meetings[m] {
					meetings++
				}
			}
			topical := title
			if len(code) > 0 {
				topical += 1
			}
			if len(cites) > 0 {
				topical += 2
			}
			if topical < minTopical {
				continue
			}
			score := topical + math.Min(float64(meetings), 2)
			da, db := docs[i], docs[j]
			sameDept := da.Department != "" && da.Department == db.Department
			sameSponsor := da.Sponsor != "" && da.Sponsor == db.Sponsor
			if sameDept {
				score += 0.5
			}
			if sameSponsor {
				score += 0.5
			}
			if score < MinRelatedScore {
				continue
			}
			var ev []string
			if len(shared) > 0 {
				sort.Slice(shared, func(x, y int) bool {
					return idf[shared[x]] > idf[shared[y]] || (idf[shared[x]] == idf[shared[y]] && shared[x] < shared[y])
				})
				words := head(shared, 6)
				for k, w := range words {
					words[k] = display[w]
				}
				ev = append(ev, "title words in common: "+strings.Join(words, ", "))
			}
			if len(code) > 0 {
				ev = append(ev, "both cite Code "+strings.Join(head(code, 3), ", "))
			}
			if len(cites) > 0 {
				ev = append(ev, "both cite "+strings.Join(head(cites, 3), ", "))
			}
			if meetings > 0 {
				ev = append(ev, fmt.Sprintf("heard at %d of the same meetings", meetings))
			}
			if sameDept {
				ev = append(ev, "same bureau")
			}
			if sameSponsor {
				ev = append(ev, "same sponsor")
			}
			out = append(out, Pair{A: da.ID, B: db.ID, Score: math.Round(score*100) / 100, Title: title, Evidence: strings.Join(ev, "; ")})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Score > out[j].Score })
	return out
}

func normTitle(t string) string {
	return strings.Join(wordRE.FindAllString(strings.ToLower(t), -1), " ")
}

func intersect(a, b map[string]bool) []string {
	var out []string
	for k := range a {
		if b[k] {
			out = append(out, k)
		}
	}
	sort.Strings(out)
	return out
}

func head(s []string, n int) []string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

var (
	wordRE    = regexp.MustCompile(`[a-z][a-z0-9]+`)
	stopWords = map[string]bool{}
)

func init() {
	for _, w := range strings.Fields(`the a an of to and for in on with by from at as or into its their this that be is are
		city portland council code title titles chapter chapters section amend amends amending add adds establish authorize
		approve adopt accept appoint update require support ordinance resolution report emergency other related
		new certain through under within amount sum not exceed agreement contract fiscal year fy`) {
		stopWords[w] = true
	}
}

func titleWords(t string) map[string]bool {
	out := map[string]bool{}
	for _, w := range wordRE.FindAllString(strings.ToLower(t), -1) {
		if len(w) < 3 || stopWords[w] {
			continue
		}
		out[stem(w)] = true
	}
	return out
}

// stem is a crude stemmer: the first five letters, enough to match
// "reduce" with "reduction" and "hazard" with "hazards".
func stem(w string) string {
	if len(w) > 5 {
		return w[:5]
	}
	return w
}

func titleIDF(docs []store.DocFeatures) map[string]float64 {
	df := map[string]int{}
	for _, d := range docs {
		for w := range titleWords(d.Title + " " + d.ShortTitle) {
			df[w]++
		}
	}
	out := map[string]float64{}
	n := float64(len(docs))
	for w, c := range df {
		out[w] = math.Log(1 + n/float64(c))
	}
	return out
}
