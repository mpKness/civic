// Package photos fetches officials' headshots from their profile pages.
//
// The roster names each person's official profile page. The headshot is
// the square portrait those pages show (on portland.gov, an image in a
// "1_1_" square image style). It is fetched once, through the polite
// fetcher, and kept in the database so visitors' browsers never contact the
// source site.
package photos

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"strings"
	"time"

	"github.com/PuerkitoBio/goquery"

	"github.com/mpKness/civic/internal/fetch"
	"github.com/mpKness/civic/internal/store"
)

// MaxBytes caps a stored headshot.
const MaxBytes = 1 << 20

// Result counts what Fetch did.
type Result struct {
	Pages   int // profile pages known
	Fetched int // photos stored this run
	Missing int // pages where no headshot was found
	Failed  int // pages or images that could not be fetched
}

// Fetch stores the headshot for every profile page that has none yet, or
// for every page when refresh is set.
func Fetch(ctx context.Context, st *store.Store, f *fetch.Client, refresh bool, log *slog.Logger) (Result, error) {
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	pages, err := st.PhotoPages(ctx)
	if err != nil {
		return Result{}, err
	}
	res := Result{Pages: len(pages)}
	for _, p := range pages {
		if p.HasPhoto && !refresh {
			continue
		}
		if err := ctx.Err(); err != nil {
			return res, err
		}
		page, err := f.Get(ctx, fetch.Request{URL: p.PageURL, PageKind: "profile", Refresh: refresh})
		if err != nil {
			log.Warn("profile page", "url", p.PageURL, "err", err)
			res.Failed++
			continue
		}
		img, err := Headshot(page.Body, firstNonEmpty(page.Record.FinalURL, p.PageURL))
		if err != nil {
			log.Warn("no headshot found", "url", p.PageURL, "err", err)
			res.Missing++
			continue
		}
		got, err := f.Get(ctx, fetch.Request{URL: img, PageKind: "photo", Accept: "image/avif,image/webp,image/png,image/jpeg,image/*;q=0.8", TTL: -1, Refresh: refresh})
		if err != nil {
			log.Warn("headshot", "url", img, "err", err)
			res.Failed++
			continue
		}
		ct := strings.ToLower(strings.TrimSpace(strings.SplitN(got.Record.ContentType, ";", 2)[0]))
		if !strings.HasPrefix(ct, "image/") || ct == "image/svg+xml" || len(got.Body) == 0 || len(got.Body) > MaxBytes {
			log.Warn("headshot is not a usable image", "url", img, "type", ct, "bytes", len(got.Body))
			res.Failed++
			continue
		}
		if err := st.SavePhoto(ctx, p.PersonID, img, ct, got.Body, time.Now()); err != nil {
			return res, err
		}
		res.Fetched++
	}
	return res, nil
}

// Headshot finds the square portrait on a profile page and returns its
// absolute URL, preferring the larger (2x) size.
func Headshot(body []byte, pageURL string) (string, error) {
	doc, err := goquery.NewDocumentFromReader(bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	base, err := url.Parse(pageURL)
	if err != nil {
		return "", err
	}
	var found string
	doc.Find("main img, img").EachWithBreak(func(_ int, img *goquery.Selection) bool {
		src, _ := img.Attr("src")
		if !strings.Contains(src, "/styles/1_1_") {
			return true
		}
		found = src
		if set, ok := img.Attr("srcset"); ok {
			for _, part := range strings.Split(set, ",") {
				f := strings.Fields(strings.TrimSpace(part))
				if len(f) == 2 && f[1] == "2x" {
					found = f[0]
				}
			}
		}
		return false
	})
	if found == "" {
		return "", errors.New("no square portrait on the page")
	}
	u, err := base.Parse(found)
	if err != nil {
		return "", fmt.Errorf("headshot url: %w", err)
	}
	if u.Scheme != "https" && u.Scheme != "http" {
		return "", fmt.Errorf("headshot url %q is not http", u)
	}
	return u.String(), nil
}

func firstNonEmpty(ss ...string) string {
	for _, s := range ss {
		if s != "" {
			return s
		}
	}
	return ""
}
