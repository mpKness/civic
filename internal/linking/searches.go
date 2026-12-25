package linking

import (
	"context"
	"strings"

	"github.com/mpKness/civic/internal/model"
	"github.com/mpKness/civic/internal/store"
	"github.com/mpKness/civic/internal/topic"
)

// Issues made from a search keep watching it: documents added since that
// match it are suggested for the issue, like the additions links suggest.

// maxPerSearch caps one search's open suggestions, best matches first, so a
// backfill crawl can't bury the review page. Deciding some lets the next
// ones in after the next crawl.
const maxPerSearch = 50

// searchSuggestions runs the searches of one issue (0: every issue) and
// returns the matches nobody has decided on.
func searchSuggestions(ctx context.Context, st *store.Store, state store.IssueState, issueID model.ID) ([]store.MemberSuggestion, error) {
	searches, err := st.IssueSearches(ctx, issueID)
	if err != nil {
		return nil, err
	}
	skip := map[[2]model.ID]bool{}
	for k := range state.RejectedMembers {
		skip[k] = true
	}
	for issue, docs := range state.Approved {
		for _, d := range docs {
			skip[[2]model.ID{issue, d}] = true
		}
	}
	var out []store.MemberSuggestion
	for _, q := range searches {
		docs, _, err := st.ListDocuments(ctx, q.Filter())
		if err != nil {
			return nil, err
		}
		n := 0
		for _, d := range docs {
			if n == maxPerSearch {
				break
			}
			key := [2]model.ID{q.IssueID, d.ID}
			if skip[key] {
				continue
			}
			if q.Topic != "" {
				if k, _ := topic.For(d.Department, d.Title); k != q.Topic {
					continue
				}
			}
			skip[key] = true // two searches may find the same document
			n++
			ev := "Matches the search “" + q.Query + "”"
			if d.Snippet != "" {
				ev += "\n" + strings.Join(strings.Fields(d.Snippet), " ") // evidence is one reason per line
			}
			out = append(out, store.MemberSuggestion{IssueID: q.IssueID, DocumentID: d.ID, Evidence: ev, SearchID: q.ID})
		}
	}
	return out, nil
}

// SuggestFromSearches refreshes one issue's search suggestions, after its
// searches change.
func SuggestFromSearches(ctx context.Context, st *store.Store, issueID model.ID) error {
	state, err := st.LoadIssueState(ctx)
	if err != nil {
		return err
	}
	ms, err := searchSuggestions(ctx, st, state, issueID)
	if err != nil {
		return err
	}
	return st.SyncSearchSuggestions(ctx, issueID, ms)
}

// addSearchSuggestions joins search suggestions to those links made. A
// document found both ways keeps both reasons and counts as found by links,
// so turning the search off doesn't withdraw it.
func addSearchSuggestions(members, found []store.MemberSuggestion) []store.MemberSuggestion {
	at := map[[2]model.ID]int{}
	for i, m := range members {
		at[[2]model.ID{m.IssueID, m.DocumentID}] = i
	}
	for _, m := range found {
		if i, ok := at[[2]model.ID{m.IssueID, m.DocumentID}]; ok {
			members[i].Evidence += "\n" + m.Evidence
			continue
		}
		members = append(members, m)
	}
	return members
}
