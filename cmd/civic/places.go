package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/mpKness/civic/internal/geo"
	"github.com/mpKness/civic/internal/places"
	"github.com/mpKness/civic/internal/source/portland"
	"github.com/mpKness/civic/internal/store"
)

const placesUsage = `usage:
  civic places [--status suggested|approved|rejected|all] [--limit N]   list document areas
  civic places suggest [--offline]                                     recompute suggestions (looks addresses up)
  civic places approve <id>
  civic places reject <id>`

// placeOptions configures area suggestions: boundaries from
// <data>/boundaries.json when present, and the Census geocoder unless
// offline or CIVIC_GEOCODER=off.
func (a *app) placeOptions(online bool) (places.Options, error) {
	o := places.Options{Neighborhoods: portland.Neighborhoods(), Log: a.log}
	ix, err := geo.Load(filepath.Join(a.dataDir, geo.FileName))
	switch {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return o, err
	default:
		o.Boundaries = ix
	}
	if online && !strings.EqualFold(os.Getenv("CIVIC_GEOCODER"), "off") {
		o.Geocoder = &places.Census{UserAgent: a.userAgent}
	}
	return o, nil
}

// suggestAreas runs area suggestions and prints a summary.
func (a *app) suggestAreas(ctx context.Context, online bool) error {
	o, err := a.placeOptions(online)
	if err != nil {
		return err
	}
	res, err := places.Suggest(ctx, a.store, o)
	if err != nil {
		return err
	}
	printAreaResult(a, res, o)
	return nil
}

func printAreaResult(a *app, res places.Result, o places.Options) {
	fmt.Fprintf(a.out, "area suggestions: %d (%d new, %d withdrawn)\n", res.Suggestions, res.Added, res.Removed)
	if res.Addresses > 0 {
		fmt.Fprintf(a.out, "addresses: %d named, %d looked up now, %d from earlier lookups, %d placed, %d not found",
			res.Addresses, res.Looked, res.Cached, res.Placed, res.NoMatch)
		if res.Failed > 0 {
			fmt.Fprintf(a.out, ", %d failed (retried next time)", res.Failed)
		}
		fmt.Fprintln(a.out)
	}
	if o.Geocoder == nil && res.Addresses > res.Cached {
		fmt.Fprintln(a.out, "  some addresses haven't been looked up yet: run civic places suggest")
	}
	if res.NoBoundaries {
		fmt.Fprintln(a.out, "  addresses can't be placed in districts until you run civic boundaries")
	}
	if res.Stopped != nil {
		fmt.Fprintln(a.out, "  warning:", res.Stopped)
	}
}

// places lists, recomputes and decides document areas.
func (a *app) places(ctx context.Context, args []string) error {
	if len(args) > 0 {
		switch args[0] {
		case "suggest":
			fs := flag.NewFlagSet("places suggest", flag.ContinueOnError)
			offline := fs.Bool("offline", false, "use earlier address lookups only")
			if err := fs.Parse(args[1:]); err != nil {
				return err
			}
			return a.suggestAreas(ctx, !*offline)
		case "approve", "reject":
			if len(args) != 2 {
				return errors.New(placesUsage)
			}
			id, err := strconv.ParseInt(strings.TrimPrefix(args[1], "#"), 10, 64)
			if err != nil {
				return errors.New(placesUsage)
			}
			status := store.LinkApproved
			if args[0] == "reject" {
				status = store.LinkRejected
			}
			if err := a.store.DecideArea(ctx, id, status, "cli"); err != nil {
				return err
			}
			fmt.Fprintf(a.out, "area #%d %s\n", id, status)
			return nil
		}
	}
	fs := flag.NewFlagSet("places", flag.ContinueOnError)
	status := fs.String("status", store.LinkSuggested, "suggested, approved, rejected or all")
	limit := fs.Int("limit", 50, "most rows to list (0: all)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return errors.New(placesUsage)
	}
	if *status == "all" {
		*status = ""
	}
	as, err := a.store.DocumentAreas(ctx, store.AreaFilter{Status: *status, Limit: *limit})
	if err != nil {
		return err
	}
	if len(as) == 0 {
		fmt.Fprintln(a.out, "no document areas; run civic places suggest after a crawl")
	}
	for _, x := range as {
		fmt.Fprintf(a.out, "#%d [%s, %s, score %.2g] %s -> %s\n  %s\n  evidence: %s\n",
			x.ID, x.Status, x.Origin, x.Score, x.Number, areaLabel(x.Layer, x.Name), x.Title, x.Evidence)
	}
	return nil
}

func areaLabel(layer, name string) string {
	switch layer {
	case "council_district":
		return "council district " + name
	case "neighborhood":
		return name + " (neighborhood)"
	case store.AreaCitywide:
		return "citywide"
	}
	return name
}
