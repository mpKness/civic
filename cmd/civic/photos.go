package main

import (
	"context"
	"errors"
	"flag"
	"fmt"

	"github.com/mpKness/civic/internal/photos"
)

// photos fetches officials' headshots from the profile pages the rosters
// name. Each crawl also fetches any that are missing.
func (a *app) photos(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("photos", flag.ContinueOnError)
	refresh := fs.Bool("refresh", false, "fetch every headshot again, not just missing ones")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return errors.New("usage: civic photos [--refresh]")
	}
	if err := a.ingest.SeedRosters(ctx); err != nil {
		return err
	}
	res, err := photos.Fetch(ctx, a.store, a.fetcher, *refresh, a.log)
	if err != nil {
		return err
	}
	fmt.Fprintf(a.out, "%d profile pages: %d headshots fetched, %d pages without one, %d failed\n", res.Pages, res.Fetched, res.Missing, res.Failed)
	return nil
}
