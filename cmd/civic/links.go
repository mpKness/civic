package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"strconv"
	"strings"

	"github.com/mpKness/civic/internal/linking"
	"github.com/mpKness/civic/internal/store"
)

const linksUsage = `usage:
  civic links [--status suggested|approved|rejected|all] [--limit N]   list links
  civic links suggest                                                  recompute suggestions
  civic links approve <id> [--kind cites|amends|replaces|repeals|related|companion]
  civic links reject <id>`

// links lists, recomputes and decides document links.
func (a *app) links(ctx context.Context, args []string) error {
	if len(args) > 0 {
		switch args[0] {
		case "suggest":
			res, err := linking.Suggest(ctx, a.store)
			if err != nil {
				return err
			}
			fmt.Fprintf(a.out, "link suggestions: %d citations, %d related pairs (%d new, %d withdrawn)\n", res.Cites, res.Related, res.Added, res.Removed)
			fmt.Fprintf(a.out, "issue suggestions: %d new issues, %d additions to approved issues (%d new, %d withdrawn)\n", res.Issues, res.IssueMembers, res.IssuesAdded, res.IssuesRemoved)
			return nil
		case "approve", "reject":
			return a.decideLink(ctx, args[0], args[1:])
		}
	}
	fs := flag.NewFlagSet("links", flag.ContinueOnError)
	status := fs.String("status", store.LinkSuggested, "suggested, approved, rejected or all")
	limit := fs.Int("limit", 50, "most links to list (0: all)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return errors.New(linksUsage)
	}
	if *status == "all" {
		*status = ""
	}
	ls, err := a.store.Links(ctx, store.LinkFilter{Status: *status, Limit: *limit})
	if err != nil {
		return err
	}
	if len(ls) == 0 {
		fmt.Fprintln(a.out, "no links; run civic links suggest after a crawl")
	}
	for _, l := range ls {
		to := l.ToNumber
		if !l.Stored {
			to += " (listed, not fetched)"
		}
		fmt.Fprintf(a.out, "#%d [%s, %s, score %.2g] %s %s %s\n  %s: %s\n  %s: %s\n  evidence: %s\n",
			l.ID, l.Status, l.Origin, l.Score, l.FromNumber, l.Kind, to, l.FromNumber, l.FromTitle, l.ToNumber, firstNonEmpty(l.ToTitle, "(title unknown)"), l.Evidence)
	}
	return nil
}

func (a *app) decideLink(ctx context.Context, verb string, args []string) error {
	fs := flag.NewFlagSet("links "+verb, flag.ContinueOnError)
	kind := fs.String("kind", "", "link type: "+strings.Join(store.LinkKinds, ", "))
	// Accept the id before or after flags.
	var idArg string
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		idArg, args = args[0], args[1:]
	}
	if err := fs.Parse(args); err != nil {
		return err
	}
	if idArg == "" && fs.NArg() == 1 {
		idArg = fs.Arg(0)
	}
	id, err := strconv.ParseInt(strings.TrimPrefix(idArg, "#"), 10, 64)
	if err != nil {
		return errors.New(linksUsage)
	}
	status := store.LinkApproved
	if verb == "reject" {
		status = store.LinkRejected
	}
	if err := a.store.DecideLink(ctx, id, status, *kind, "cli"); err != nil {
		return err
	}
	fmt.Fprintf(a.out, "link #%d %s\n", id, status)
	return nil
}
