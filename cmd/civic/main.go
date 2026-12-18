// Command civic ingests and shows local government records.
//
//	civic fetch <url>                 fetch one page, store it raw, parse it
//	civic crawl --since 2026-01-01    discover and ingest documents by meeting date
//	civic catalog                     record every listed document (number, title, URL)
//	civic links suggest               suggest links between documents for review
//	civic places suggest              suggest areas of the city documents are about
//	civic show <doc-number>           print a document with its full history
//	civic reparse                     re-run parsers over stored pages (offline)
//	civic boundaries                  download district and neighborhood boundaries
//	civic serve --addr :8080           serve the web UI and JSON API
//	civic hash-password               hash the admin password for CIVIC_ADMIN_PASSWORD_HASH
//	civic version                     print the build version
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"time"

	"github.com/mpKness/civic/internal/fetch"
	"github.com/mpKness/civic/internal/ingest"
	"github.com/mpKness/civic/internal/photos"
	"github.com/mpKness/civic/internal/places"
	"github.com/mpKness/civic/internal/privacy"
	"github.com/mpKness/civic/internal/rawstore"
	"github.com/mpKness/civic/internal/source"
	"github.com/mpKness/civic/internal/source/metro"
	"github.com/mpKness/civic/internal/source/portland"
	"github.com/mpKness/civic/internal/store"
	"github.com/mpKness/civic/internal/web"
)

const usage = `civic: follow local government records

Usage:
  civic [global flags] fetch [--refresh] <url>
  civic [global flags] crawl --since YYYY-MM-DD [--until YYYY-MM-DD] [--no-testimony] [--with-files] [--refresh] [--limit N] [--adapter ID]
  civic [global flags] catalog [<number>]
  civic [global flags] links [suggest | approve <id> [--kind K] | reject <id>] [--status S]
  civic [global flags] issues [show <slug> | approve <id> [--title T] | reject <id>] [--status S]
  civic [global flags] places [suggest [--offline] | approve <id> | reject <id>] [--status S]
  civic [global flags] show [--show-private] <doc-number>
  civic [global flags] reparse [--adapter ID]
  civic [global flags] names [--kind individual|organization|official] [--by rule|override|source] [--hash NAME]
  civic [global flags] boundaries [--layers file.json] [--refresh]
  civic [global flags] photos [--refresh]
  civic [global flags] serve [--addr :8080] [--read-only] [--allow-host names] [--show-private] [--client-ip-header H]
  civic hash-password < password
  civic version

Admin sign-in: set CIVIC_ADMIN_PASSWORD_HASH to the output of
` + "`civic hash-password`" + ` (or CIVIC_ADMIN_PASSWORD to the password itself, for
local use). Without either, nobody can sign in and crawls, review and the
Status page are unavailable in the web UI.

Global flags:
`

// version is set at link time: go build -ldflags "-X main.version=v1.2.3".
var version string

// app holds what every subcommand needs.
type app struct {
	dataDir string
	dbPath  string
	store   *store.Store
	raw     *rawstore.Store
	ingest  *ingest.Ingester
	fetcher *fetch.Client
	out     io.Writer
	// userAgent is sent with every request, including address lookups.
	userAgent string
	log       *slog.Logger
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err := run(ctx, os.Args[1:], os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "civic:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	global := flag.NewFlagSet("civic", flag.ContinueOnError)
	global.SetOutput(stderr)
	global.Usage = func() {
		fmt.Fprint(stderr, usage)
		global.PrintDefaults()
	}
	dataDir := global.String("data", envOr("CIVIC_DATA", "data"), "data directory (database and raw pages)")
	dbPath := global.String("db", "", "database path (default <data>/civic.db)")
	ua := global.String("user-agent", envOr("CIVIC_USER_AGENT", fetch.DefaultUserAgent), "User-Agent sent with every request; include a contact URL")
	interval := global.Duration("interval", 2*time.Second, "minimum delay between requests to the same host")
	verbose := global.Bool("v", false, "verbose logging")
	overrides := global.String("testimony-overrides", "", "manual corrections for testimony names, JSON (default <data>/testimony-overrides.json if present)")
	if err := global.Parse(args); err != nil {
		return err
	}
	if global.NArg() == 0 {
		global.Usage()
		return errors.New("missing command")
	}
	switch global.Arg(0) {
	case "help", "-h", "--help":
		global.Usage()
		return nil
	case "version", "--version":
		printVersion(stdout)
		return nil
	case "hash-password":
		return hashPassword(os.Stdin, stdout, stderr)
	case "fetch", "crawl", "catalog", "links", "issues", "places", "show", "reparse", "serve", "names", "boundaries", "photos":
	default:
		global.Usage()
		return fmt.Errorf("unknown command %q", global.Arg(0))
	}
	if *interval < time.Second {
		return errors.New("--interval must be at least 1s")
	}

	level := slog.LevelWarn
	if *verbose {
		level = slog.LevelInfo
	}
	log := slog.New(slog.NewTextHandler(stderr, &slog.HandlerOptions{Level: level}))

	if err := os.MkdirAll(*dataDir, 0o755); err != nil {
		return err
	}
	if *dbPath == "" {
		*dbPath = filepath.Join(*dataDir, "civic.db")
	}
	st, err := store.Open(*dbPath)
	if err != nil {
		return fmt.Errorf("open database %s (is the data directory writable?): %w", *dbPath, err)
	}
	defer st.Close()
	raw, err := rawstore.New(filepath.Join(*dataDir, "raw"))
	if err != nil {
		return err
	}
	f := fetch.New(st, raw, fetch.Options{UserAgent: *ua, MinInterval: *interval, Logger: log})
	reg := source.NewRegistry(portland.New(), metro.New())
	if *overrides == "" {
		*overrides = filepath.Join(*dataDir, "testimony-overrides.json")
	}
	cls, err := privacy.NewClassifier(*overrides)
	if err != nil {
		return fmt.Errorf("testimony overrides: %w", err)
	}
	in := ingest.New(st, raw, f, reg, log)
	in.Classifier = cls
	a := &app{dataDir: *dataDir, dbPath: *dbPath, store: st, raw: raw, ingest: in, fetcher: f, out: stdout, log: log, userAgent: *ua}
	in.AfterCrawl = func(ctx context.Context) {
		o, err := a.placeOptions(true)
		if err == nil {
			var res places.Result
			if res, err = places.Suggest(ctx, st, o); err == nil {
				log.Info("area suggestions", "suggestions", res.Suggestions, "new", res.Added, "withdrawn", res.Removed, "looked_up", res.Looked, "failed", res.Failed)
			}
		}
		if err != nil {
			log.Warn("area suggestions failed", "err", err)
		}
		// Headshots for anyone in the roster who has none yet.
		if res, err := photos.Fetch(ctx, st, f, false, log); err != nil {
			log.Warn("headshots failed", "err", err)
		} else if res.Fetched > 0 {
			log.Info("headshots", "fetched", res.Fetched, "missing", res.Missing, "failed", res.Failed)
		}
	}

	cmd, rest := global.Arg(0), global.Args()[1:]
	switch cmd {
	case "fetch":
		return a.fetch(ctx, rest)
	case "crawl":
		return a.crawl(ctx, rest)
	case "catalog":
		return a.catalog(ctx, rest)
	case "links":
		return a.links(ctx, rest)
	case "issues":
		return a.issues(ctx, rest)
	case "places":
		return a.places(ctx, rest)
	case "show":
		return a.show(ctx, rest)
	case "reparse":
		return a.reparse(ctx, rest)
	case "serve":
		return a.serve(ctx, rest)
	case "names":
		return a.names(ctx, rest)
	case "boundaries":
		return a.boundaries(ctx, rest)
	case "photos":
		return a.photos(ctx, rest)
	}
	return fmt.Errorf("unknown command %q", cmd)
}

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func printVersion(w io.Writer) {
	b := web.ReadBuildInfo(version)
	v := b.Version
	if v == "" {
		v = "dev"
	}
	fmt.Fprintf(w, "civic %s", v)
	if b.Commit != "" {
		c := b.Commit
		if len(c) > 12 {
			c = c[:12]
		}
		fmt.Fprintf(w, " (commit %s", c)
		if b.Modified {
			fmt.Fprint(w, ", modified")
		}
		fmt.Fprint(w, ")")
	}
	fmt.Fprintf(w, " %s\n", b.GoVersion)
}
