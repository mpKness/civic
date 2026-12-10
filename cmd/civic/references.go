package main

import (
	"context"
	"fmt"
	"strings"
)

// printReferences lists what a document cites and which documents cite it.
func (a *app) printReferences(ctx context.Context, docID int64) error {
	w := a.out
	refs, err := a.store.ResolveReferences(ctx, docID)
	if err != nil {
		return err
	}
	if len(refs) > 0 {
		fmt.Fprintln(w, "\nReferences")
		for _, r := range refs {
			var state string
			switch {
			case r.Kind == "code":
				state = "City Code"
			case r.Target != 0:
				state = "-> " + r.TargetExternalID
			case r.Listed != nil:
				state = "-> " + firstNonEmpty(r.Listed.ExternalID, r.Listed.URL) + " (listed, not fetched)"
			default:
				state = "unmatched"
			}
			if r.CitedBy >= boilerplateMin {
				state += fmt.Sprintf(", cited by %d documents", r.CitedBy)
			}
			fmt.Fprintf(w, "  - %s %s  [%s]\n    %s\n", strings.ReplaceAll(r.Kind, "_", " "), r.Value, state, r.Context)
		}
	}
	cites, err := a.store.CitationsOf(ctx, docID)
	if err != nil {
		return err
	}
	if len(cites) > 0 {
		fmt.Fprintln(w, "\nCited by")
		for _, c := range cites {
			fmt.Fprintf(w, "  - %s %s\n    %s\n", c.ExternalID, c.Title, c.Reference.Context)
		}
	}
	return nil
}

// boilerplateMin is the citation count at which show notes how common a
// reference is (e.g. the impact statement rule on most ordinances).
const boilerplateMin = 10
