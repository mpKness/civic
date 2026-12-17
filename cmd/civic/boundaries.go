package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"path/filepath"
	"time"

	"github.com/mpKness/civic/internal/fetch"
	"github.com/mpKness/civic/internal/geo"
)

// boundaries downloads public boundary layers (council districts,
// neighborhoods, Metro districts, ...) into <data>/boundaries.json, which
// `civic serve` uses to answer "which district am I in?".
func (a *app) boundaries(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("boundaries", flag.ContinueOnError)
	layersPath := fs.String("layers", "", "JSON list of layers to download instead of the built-in ones")
	refresh := fs.Bool("refresh", false, "download again even if a copy from the last 24 hours is cached")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return errors.New("usage: civic boundaries [--layers file.json] [--refresh]")
	}
	layers := geo.DefaultLayers
	if *layersPath != "" {
		var err error
		if layers, err = geo.LoadLayers(*layersPath); err != nil {
			return err
		}
	}
	get := func(ctx context.Context, url string) ([]byte, error) {
		res, err := a.fetcher.Get(ctx, fetch.Request{URL: url, AdapterID: "geo", PageKind: "boundary", Refresh: *refresh})
		if err != nil {
			return nil, err
		}
		return res.Body, nil
	}
	f := &geo.File{FetchedAt: time.Now().UTC()}
	for _, l := range layers {
		ld, err := geo.DownloadLayer(ctx, get, l)
		if err != nil {
			return fmt.Errorf("%s (%s): %w", l.ID, l.URL, err)
		}
		fmt.Fprintf(a.out, "%-18s %4d areas  (%s)\n", l.ID, len(ld.Features), l.Attribution)
		f.Layers = append(f.Layers, *ld)
	}
	if _, err := geo.NewIndex(f); err != nil {
		return err
	}
	path := filepath.Join(a.dataDir, geo.FileName)
	if err := geo.Save(path, f); err != nil {
		return err
	}
	fmt.Fprintf(a.out, "saved %s; a running civic serve picks it up on the next lookup\n", path)
	return nil
}
