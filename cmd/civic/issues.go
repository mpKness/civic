package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"strconv"
	"strings"

	"github.com/mpKness/civic/internal/store"
)

const issuesUsage = `usage:
  civic issues [--status suggested|approved|all]   list issues with their documents
  civic issues show <slug>                         one issue with its timeline
  civic issues approve <id> [--title T]
  civic issues reject <id>`

// issues lists, shows and decides issues.
func (a *app) issues(ctx context.Context, args []string) error {
	if len(args) > 0 {
		switch args[0] {
		case "show":
			if len(args) != 2 {
				return errors.New(issuesUsage)
			}
			return a.showIssue(ctx, args[1])
		case "approve", "reject":
			return a.decideIssue(ctx, args[0], args[1:])
		}
	}
	fs := flag.NewFlagSet("issues", flag.ContinueOnError)
	status := fs.String("status", "all", "suggested, approved or all")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return errors.New(issuesUsage)
	}
	if *status == "all" {
		*status = ""
	}
	is, err := a.store.Issues(ctx, *status)
	if err != nil {
		return err
	}
	if len(is) == 0 {
		fmt.Fprintln(a.out, "no issues; suggestions appear after a crawl or civic links suggest")
	}
	for _, v := range is {
		fmt.Fprintf(a.out, "#%d %s  [%s, %s to %s, /%s]\n", v.ID, v.Title, v.Status, v.FirstDate, v.LastDate, v.Slug)
		for _, m := range v.Members {
			note := ""
			if v.Status == store.IssueApproved && m.Status == store.IssueSuggested {
				note = " (suggested addition)"
			}
			fmt.Fprintf(a.out, "  - %s %s%s\n", m.Number, m.Title, note)
		}
		if v.Status == store.IssueSuggested && v.Evidence != "" {
			fmt.Fprintf(a.out, "  why: %s\n", strings.ReplaceAll(v.Evidence, "\n", "\n       "))
		}
	}
	return nil
}

func (a *app) showIssue(ctx context.Context, key string) error {
	v, err := a.store.IssueBySlug(ctx, key)
	if err != nil {
		return fmt.Errorf("issue %q: %w", key, err)
	}
	fmt.Fprintf(a.out, "%s  [%s]\n", v.Title, v.Status)
	if v.Summary != "" {
		fmt.Fprintln(a.out, v.Summary)
	}
	tl, err := a.store.IssueTimeline(ctx, v.ID)
	if err != nil {
		return err
	}
	fmt.Fprintln(a.out, "\nTimeline")
	for _, t := range tl {
		fmt.Fprintf(a.out, "  %s  %s  %s  %s\n", t.Date, t.Number, firstNonEmpty(t.ActionRaw, t.Action), t.Body)
	}
	return nil
}

func (a *app) decideIssue(ctx context.Context, verb string, args []string) error {
	fs := flag.NewFlagSet("issues "+verb, flag.ContinueOnError)
	title := fs.String("title", "", "title to approve the issue with")
	var idArg string
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		idArg, args = args[0], args[1:]
	}
	if err := fs.Parse(args); err != nil {
		return err
	}
	id, err := strconv.ParseInt(strings.TrimPrefix(idArg, "#"), 10, 64)
	if err != nil {
		return errors.New(issuesUsage)
	}
	d := store.IssueDecision{Status: store.IssueApproved, Title: *title}
	if verb == "reject" {
		d = store.IssueDecision{Status: store.IssueRejected}
	}
	if err := a.store.DecideIssue(ctx, id, d); err != nil {
		return err
	}
	fmt.Fprintf(a.out, "issue #%d %s\n", id, d.Status)
	return nil
}
