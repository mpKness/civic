package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/mpKness/civic/internal/ingest"
	"github.com/mpKness/civic/internal/model"
	"github.com/mpKness/civic/internal/privacy"
	"github.com/mpKness/civic/internal/source"
	"github.com/mpKness/civic/internal/store"
)

func (a *app) fetch(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("fetch", flag.ContinueOnError)
	refresh := fs.Bool("refresh", false, "ignore the cache")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return errors.New("usage: civic fetch [--refresh] <url>")
	}
	out, err := a.ingest.FetchURL(ctx, fs.Arg(0), *refresh, source.DiscoverQuery{})
	if err != nil {
		return err
	}
	src := "fetched"
	if out.FromCache {
		src = "from cache"
	}
	fmt.Fprintf(a.out, "%s %s (%s, record #%d, %d bytes, sha256 %s)\n", out.Kind, out.Record.URL, src, out.Record.ID, out.Record.Size, short(out.Record.SHA256))
	for _, id := range out.Documents {
		g, err := a.store.LoadDocument(ctx, id)
		if err != nil {
			return err
		}
		fmt.Fprintf(a.out, "saved %s: %s (%d history entries, %d amendments, %d files)\n",
			g.Document.ExternalID, g.Document.Title, len(g.Events), len(g.Amendments), len(g.Files))
	}
	if out.Testimony > 0 {
		fmt.Fprintf(a.out, "saved %d testimony items\n", out.Testimony)
	}
	printUnresolved(a, out.Unresolved)
	return nil
}

// adapterIDs lists the registered sources, for help text.
func (a *app) adapterIDs() string {
	var ids []string
	for _, ad := range a.ingest.Registry.All() {
		ids = append(ids, ad.Info().ID)
	}
	return strings.Join(ids, ", ")
}

func (a *app) crawl(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("crawl", flag.ContinueOnError)
	since := fs.String("since", "", "earliest meeting date, YYYY-MM-DD (required)")
	until := fs.String("until", "", "latest meeting date, YYYY-MM-DD")
	noTestimony := fs.Bool("no-testimony", false, "skip each document's testimony page")
	withFiles := fs.Bool("with-files", false, "also download attached PDFs (can be very large)")
	refresh := fs.Bool("refresh", false, "refetch documents even if cached")
	limit := fs.Int("limit", 0, "stop after this many documents")
	adapter := fs.String("adapter", "", "only this source: "+a.adapterIDs()+" (default: all)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *since == "" {
		return errors.New("usage: civic crawl --since YYYY-MM-DD [--adapter ID]")
	}
	if _, ok := a.ingest.Registry.ByID(*adapter); *adapter != "" && !ok {
		return fmt.Errorf("unknown adapter %q (have %s)", *adapter, a.adapterIDs())
	}
	q := source.DiscoverQuery{Now: time.Now()}
	var err error
	if q.Since, err = model.ParseDate(*since); err != nil {
		return err
	}
	if *until != "" {
		if q.Until, err = model.ParseDate(*until); err != nil {
			return err
		}
	}
	start := time.Now()
	// Record the run so it shows in the web UI's crawl history.
	run := store.CrawlRun{Trigger: "cli", Status: store.CrawlRunning, StartedAt: start.UTC(), Since: q.Since, Until: q.Until,
		Limit: *limit, Testimony: !*noTestimony, Files: *withFiles, Refresh: *refresh, Adapter: *adapter}
	if err := a.store.InsertCrawlRun(ctx, &run); err != nil {
		return err
	}
	stats, err := a.ingest.Crawl(ctx, q, ingest.CrawlOptions{AdapterID: *adapter, Testimony: !*noTestimony, Files: *withFiles, Refresh: *refresh, Limit: *limit})
	run.FinishedAt = time.Now().UTC()
	switch {
	case err == nil:
		run.Status = store.CrawlSucceeded
	case errors.Is(err, context.Canceled):
		run.Status = store.CrawlCancelled
	default:
		run.Status, run.Error = store.CrawlFailed, err.Error()
	}
	if stats != nil {
		run.IndexPages, run.Documents, run.TestimonyItems = stats.IndexPages, stats.Documents, stats.Testimony
		run.Agendas = stats.Agendas
		run.FilesFetched, run.FromCache, run.Errors, run.Unresolved = stats.Files, stats.FromCache, stats.Errors, stats.Unresolved
	}
	if ferr := a.store.FinishCrawlRun(context.WithoutCancel(ctx), &run); ferr != nil {
		a.log.Warn("could not record crawl run", "err", ferr)
	}
	if stats != nil {
		fmt.Fprintf(a.out, "crawl since %s: %d index pages, %d documents, %d agendas, %d testimony items, %d files (%d from cache) in %s\n",
			q.Since, stats.IndexPages, stats.Documents, stats.Agendas, stats.Testimony, stats.Files, stats.FromCache, time.Since(start).Round(time.Second))
		for _, e := range stats.Errors {
			fmt.Fprintln(a.out, "  error:", e)
		}
		printUnresolvedCounts(a, stats.Unresolved)
	}
	return err
}

func (a *app) reparse(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("reparse", flag.ContinueOnError)
	adapter := fs.String("adapter", "", "only records from this adapter")
	if err := fs.Parse(args); err != nil {
		return err
	}
	stats, err := a.ingest.Reparse(ctx, *adapter)
	if err != nil {
		return err
	}
	fmt.Fprintf(a.out, "reparsed: %d documents, %d testimony items\n", stats.Documents, stats.Testimony)
	for _, e := range stats.Errors {
		fmt.Fprintln(a.out, "  error:", e)
	}
	printUnresolvedCounts(a, stats.Unresolved)
	// Places may have changed; refresh area suggestions from earlier
	// address lookups only (reparse stays offline).
	return a.suggestAreas(ctx, false)
}

func (a *app) show(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("show", flag.ContinueOnError)
	showPrivate := fs.Bool("show-private", false, "show private individuals' names in testimony (local admin use)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return errors.New("usage: civic show <doc-number>")
	}
	ids, err := a.store.FindDocuments(ctx, fs.Arg(0))
	if err != nil {
		return err
	}
	if len(ids) == 0 {
		return fmt.Errorf("no document %q in the database; try civic fetch <url> first", fs.Arg(0))
	}
	var policy privacy.Policy = privacy.Default{}
	if *showPrivate {
		policy = privacy.ShowAll{}
	}
	for i, id := range ids {
		if i > 0 {
			fmt.Fprintln(a.out)
		}
		if err := a.printDocument(ctx, id, policy); err != nil {
			return err
		}
	}
	return nil
}

func (a *app) printDocument(ctx context.Context, id model.ID, policy privacy.Policy) error {
	g, err := a.store.LoadDocument(ctx, id)
	if err != nil {
		return err
	}
	d := g.Document
	w := a.out
	names := a.personNames(ctx)

	header := d.ExternalID
	for _, x := range g.Identifiers {
		if x.Scheme != "document_number" {
			header += fmt.Sprintf("  %s %s", strings.ReplaceAll(strings.TrimSuffix(x.Scheme, "_number"), "_", " "), x.Value)
		}
	}
	status := firstNonEmpty(d.StatusRaw, "status not shown")
	if d.AmendedByBody {
		status += ", amended"
	}
	fmt.Fprintf(w, "%s  [%s, %s]\n", header, strings.ReplaceAll(d.DocType, "_", " "), status)
	fmt.Fprintf(w, "%s\n", d.Title)
	if d.ShortTitle != "" {
		fmt.Fprintf(w, "(%s)\n", d.ShortTitle)
	}
	field(w, "Introduced by", d.IntroducedByText)
	field(w, "Department", d.Department)
	field(w, "Final action", d.FinalActionDate.String())
	field(w, "Effective", d.EffectiveDate.String())
	if rec, err := a.store.SourceRecordByID(ctx, d.SourceRecordID); err == nil {
		field(w, "Source", fmt.Sprintf("%s (fetched %s, record #%d)", firstNonEmpty(d.CanonicalURL, rec.URL), rec.FetchedAt.Format("2006-01-02 15:04 MST"), rec.ID))
	}
	if issues, err := a.store.IssuesForDocument(ctx, d.ID); err == nil && len(issues) > 0 {
		var t []string
		for _, i := range issues {
			t = append(t, i.Title)
		}
		field(w, "Issues", strings.Join(t, "; "))
	}

	fmt.Fprintln(w, "\nHistory")
	for _, e := range g.Events {
		kind := ""
		if e.Event.AgendaKind != "" {
			kind = " (" + e.Event.AgendaKind + ")"
		}
		fmt.Fprintf(w, "%2d. %s  %s%s: %s\n", e.Event.Seq, e.Event.OccurredOn, firstNonEmpty(e.BodyName, "unknown body"), kind, e.Event.ActionRaw)
		if e.Meeting != nil && e.Meeting.AgendaURL != "" {
			fmt.Fprintf(w, "      agenda: %s\n", e.Meeting.AgendaURL)
		}
		rollsByMotion := map[int][]model.RollCallGraph{}
		for _, rc := range e.RollCalls {
			rollsByMotion[rc.MotionIndex] = append(rollsByMotion[rc.MotionIndex], rc)
		}
		for mi, m := range e.Motions {
			fmt.Fprintf(w, "      %s\n", m.TextRaw)
			line := fmt.Sprintf("        moved by %s, seconded by %s", who(names, m.MoverNameRaw, m.MoverPersonID), who(names, m.SeconderNameRaw, m.SeconderPersonID))
			if m.Result != "" {
				line += "; " + strings.ReplaceAll(string(m.Result), "_", " ")
			}
			fmt.Fprintln(w, line)
			for _, rc := range rollsByMotion[mi] {
				printRollCall(w, names, rc, "        ")
			}
		}
		for _, rc := range rollsByMotion[-1] {
			printRollCall(w, names, rc, "      ")
		}
		for _, n := range strings.Split(e.Event.NotesRaw, "\n") {
			if n != "" {
				fmt.Fprintf(w, "      %s\n", n)
			}
		}
	}

	if len(g.Amendments) > 0 {
		fmt.Fprintln(w, "\nAmendments")
		for _, am := range g.Amendments {
			meta := []string{}
			if am.Status != "" {
				meta = append(meta, strings.ReplaceAll(am.Status, "_", " "))
			}
			if !am.OfferedOn.IsZero() {
				meta = append(meta, am.OfferedOn.String())
			}
			m := ""
			if len(meta) > 0 {
				m = " [" + strings.Join(meta, ", ") + "]"
			}
			fmt.Fprintf(w, "  - %s%s\n    %s\n", am.Label, m, am.FileURL)
		}
	}
	if len(g.Files) > 0 {
		fmt.Fprintln(w, "\nFiles")
		for _, f := range g.Files {
			size := ""
			if f.SizeText != "" {
				size = " (" + f.SizeText + ")"
			}
			got := ""
			if f.FetchedRecordID != 0 {
				got = " [downloaded]"
			}
			fmt.Fprintf(w, "  - [%s] %s%s%s\n    %s\n", strings.ReplaceAll(string(f.Kind), "_", " "), f.Label, size, got, f.URL)
		}
	}

	if err := a.printReferences(ctx, d.ID); err != nil {
		return err
	}

	ts, err := a.store.Testimony(ctx, d.ID)
	if err != nil {
		return err
	}
	fmt.Fprintf(w, "\nWritten testimony: %d items", len(ts))
	if len(ts) == 0 {
		fmt.Fprintln(w, " (none published as web entries; check the files above)")
		return nil
	}
	counts := map[string]int{}
	for _, t := range ts {
		counts[firstNonEmpty(t.PositionRaw, "no position given")]++
	}
	var keys []string
	for k := range counts {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var parts []string
	for _, k := range keys {
		parts = append(parts, fmt.Sprintf("%s: %d", k, counts[k]))
	}
	fmt.Fprintf(w, " (%s)\n", strings.Join(parts, ", "))
	tg := privacy.Group(ts, policy)
	entry := func(e privacy.Entry) string {
		if e.Count > 1 {
			return fmt.Sprintf("%s, %s (%d entries)", e.Name, e.Position, e.Count)
		}
		return fmt.Sprintf("%s, %s", e.Name, e.Position)
	}
	if len(tg.Named) > 0 {
		fmt.Fprintln(w, "  Organizations and officials:")
		for _, e := range tg.Named {
			fmt.Fprintln(w, "    -", entry(e))
		}
	}
	if len(tg.Affiliated) > 0 {
		fmt.Fprintln(w, "  Individuals who named a group (names withheld):")
		for _, e := range tg.Affiliated {
			fmt.Fprintln(w, "    -", entry(e))
		}
	}
	if tg.PrivateTotal > 0 {
		var parts []string
		for _, e := range tg.Private {
			parts = append(parts, fmt.Sprintf("%s: %d", e.Position, e.Count))
		}
		fmt.Fprintf(w, "  Other individuals (names withheld): %d (%s)\n", tg.PrivateTotal, strings.Join(parts, ", "))
	}
	return nil
}

func printRollCall(w interface{ Write([]byte) (int, error) }, names map[model.ID]string, rc model.RollCallGraph, indent string) {
	head := "vote"
	if rc.RollCall.QuestionRaw != "" {
		head = "vote on " + rc.RollCall.QuestionRaw
	}
	if rc.RollCall.Result != "" {
		head += ": " + strings.ReplaceAll(string(rc.RollCall.Result), "_", " ")
	}
	fmt.Fprintf(w, "%s%s\n", indent, head)
	order := []string{}
	groups := map[string][]string{}
	for _, v := range rc.Votes {
		k := firstNonEmpty(v.ValueRaw, string(v.Value))
		if _, ok := groups[k]; !ok {
			order = append(order, k)
		}
		groups[k] = append(groups[k], who(names, v.NameRaw, v.PersonID))
	}
	for _, k := range order {
		fmt.Fprintf(w, "%s  %s (%d): %s\n", indent, k, len(groups[k]), strings.Join(groups[k], ", "))
	}
}

// who shows the source's name, flagging names that matched no person.
func who(names map[model.ID]string, raw string, id model.ID) string {
	if raw == "" {
		return "(not recorded)"
	}
	if id == 0 {
		return raw + " (?)"
	}
	return raw
}

func (a *app) personNames(ctx context.Context) map[model.ID]string {
	out := map[model.ID]string{}
	rows, err := a.store.DB().QueryContext(ctx, `SELECT id, display_name FROM person`)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id model.ID
		var n string
		if rows.Scan(&id, &n) == nil {
			out[id] = n
		}
	}
	return out
}

func field(w interface{ Write([]byte) (int, error) }, label, value string) {
	if value != "" {
		fmt.Fprintf(w, "%-14s %s\n", label+":", value)
	}
}

func printUnresolved(a *app, names []string) {
	if len(names) == 0 {
		return
	}
	fmt.Fprintf(a.out, "%d names matched no one in the roster (stored unresolved):\n", len(names))
	for _, n := range names {
		fmt.Fprintln(a.out, "  -", n)
	}
}

func printUnresolvedCounts(a *app, m map[string]int) {
	if len(m) == 0 {
		return
	}
	var keys []string
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	fmt.Fprintf(a.out, "%d names matched no one in the roster (stored unresolved):\n", len(keys))
	for _, k := range keys {
		fmt.Fprintf(a.out, "  - %s (x%d)\n", k, m[k])
	}
}

func short(sum string) string {
	if len(sum) > 12 {
		return sum[:12]
	}
	return sum
}

func firstNonEmpty(ss ...string) string {
	for _, s := range ss {
		if s != "" {
			return s
		}
	}
	return ""
}
