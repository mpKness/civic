package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"text/tabwriter"

	"github.com/mpKness/civic/internal/model"
	"github.com/mpKness/civic/internal/privacy"
)

// names lists testimony submitter names with how each was classified and
// what the public view shows, so mistakes can be corrected in the overrides
// file. It prints private names: it is a local admin tool.
func (a *app) names(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("names", flag.ContinueOnError)
	kind := fs.String("kind", "", "only this kind: individual, organization or official")
	by := fs.String("by", "", "only names classified by: rule, override or source")
	hash := fs.String("hash", "", "print the sha256 an override needs to match this name, and exit")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *hash != "" {
		fmt.Fprintln(a.out, privacy.NameHash(*hash))
		return nil
	}
	if fs.NArg() != 0 {
		return errors.New("usage: civic names [--kind K] [--by B] [--hash NAME]")
	}
	list, err := a.store.SubmitterNames(ctx, *kind, *by)
	if err != nil {
		return err
	}
	if len(list) == 0 {
		fmt.Fprintln(a.out, "no testimony stored yet (run a crawl, or reparse after upgrading)")
		return nil
	}
	tw := tabwriter.NewWriter(a.out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "COUNT\tKIND\tBY\tSHOWN PUBLICLY AS\tNAME AS SUBMITTED")
	counts := map[model.SubmitterKind]int{}
	for _, n := range list {
		shown, _ := privacy.Default{}.DisplayName(model.Testimony{SubmitterName: n.Name, SubmitterKind: n.Kind, Organization: n.Organization})
		k := string(n.Kind)
		if k == "" {
			k = "unknown"
		}
		fmt.Fprintf(tw, "%d\t%s\t%s\t%s\t%s\n", n.Count, k, firstNonEmpty(n.ClassifiedBy, "-"), shown, n.Name)
		counts[n.Kind] += n.Count
	}
	tw.Flush()
	fmt.Fprintf(a.out, "\n%d organization, %d individual, %d official, %d unknown entries.\n",
		counts[model.SubmitterOrganization], counts[model.SubmitterIndividual], counts[model.SubmitterOfficial], counts[model.SubmitterUnknown])
	fmt.Fprintln(a.out, "To correct one, add it to <data>/testimony-overrides.json and run civic reparse.")
	return nil
}
