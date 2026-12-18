// Package ingest connects fetching, parsing and storage:
// fetch a URL (politely, recorded), hand the stored record to the matching
// adapter, resolve bodies and people, and save the result with provenance.
package ingest

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"strings"
	"time"

	"github.com/mpKness/civic/internal/fetch"
	"github.com/mpKness/civic/internal/model"
	"github.com/mpKness/civic/internal/privacy"
	"github.com/mpKness/civic/internal/rawstore"
	"github.com/mpKness/civic/internal/source"
	"github.com/mpKness/civic/internal/store"
)

// Ingester runs ingestion for a set of adapters.
type Ingester struct {
	Store    *store.Store
	Raw      *rawstore.Store
	Fetcher  *fetch.Client
	Registry *source.Registry
	Log      *slog.Logger
	// Classifier decides whether testimony submitters are organizations or
	// individuals when the source doesn't say. Nil leaves them unknown
	// (and so withheld).
	Classifier *privacy.Classifier
	// AfterCrawl, if set, runs after a crawl that stored documents, after
	// link suggestions (it refreshes area suggestions). It logs its own
	// failures: the crawl itself succeeded.
	AfterCrawl func(context.Context)

	setup      map[string]*adapterState
	aliasCache map[model.ID][]model.PersonAlias // by body
}

type adapterState struct {
	jurisdiction model.Jurisdiction
	bodies       map[string]model.Body // by source name
}

// New returns an Ingester.
func New(st *store.Store, raw *rawstore.Store, f *fetch.Client, reg *source.Registry, log *slog.Logger) *Ingester {
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	return &Ingester{Store: st, Raw: raw, Fetcher: f, Registry: reg, Log: log, setup: map[string]*adapterState{}, aliasCache: map[model.ID][]model.PersonAlias{}}
}

// Outcome reports what one processed record produced.
type Outcome struct {
	Record     model.SourceRecord
	Kind       source.PageKind
	Documents  []model.ID
	Testimony  int
	Catalog    int // listing rows recorded
	Agendas    int // agenda pages saved
	Links      []source.Link
	Unresolved []string // names that matched no person
	FromCache  bool
}

// FetchURL fetches one URL and ingests it.
func (in *Ingester) FetchURL(ctx context.Context, rawURL string, refresh bool, q source.DiscoverQuery) (*Outcome, error) {
	a, kind, err := in.Registry.Match(rawURL)
	if err != nil {
		return nil, err
	}
	req := fetch.Request{URL: rawURL, AdapterID: a.Info().ID, PageKind: string(kind), Refresh: refresh, Accept: a.Info().Accept, UserAgent: a.Info().UserAgent}
	if kind == source.KindFile {
		req.TTL = -1 // published files don't change; keep them forever
	}
	res, err := in.Fetcher.Get(ctx, req)
	if err != nil {
		return nil, err
	}
	out, err := in.Process(ctx, a, res.Record, res.Body, q, in.FetchParts(a, refresh))
	if out != nil {
		out.FromCache = res.FromCache
	}
	return out, err
}

// PartSource returns one part a source.Bundler asked for: fetched politely
// during a crawl, or the stored copy during a reparse.
type PartSource func(ctx context.Context, url string) (*fetch.Result, error)

// FetchParts returns a PartSource that fetches through the fetcher, so parts
// are cached, rate limited and recorded like any page.
func (in *Ingester) FetchParts(a source.Adapter, refresh bool) PartSource {
	return func(ctx context.Context, rawURL string) (*fetch.Result, error) {
		req := fetch.Request{URL: rawURL, AdapterID: a.Info().ID, Refresh: refresh, Accept: a.Info().Accept, UserAgent: a.Info().UserAgent}
		if u, err := url.Parse(rawURL); err == nil {
			if k, ok := a.Classify(u); ok {
				req.PageKind = string(k)
			}
		}
		return in.Fetcher.Get(ctx, req)
	}
}

// StoredParts returns a PartSource that reads the latest stored copies only.
func (in *Ingester) StoredParts() PartSource {
	return func(ctx context.Context, rawURL string) (*fetch.Result, error) {
		return in.Fetcher.Cached(ctx, rawURL)
	}
}

// maxPartRounds bounds how many times a Bundler may ask for more parts.
const maxPartRounds = 4

// gather collects the parts a bundling adapter needs for rec. A part that
// can't be had is logged and left out; the adapter decides what that means.
func (in *Ingester) gather(ctx context.Context, b source.Bundler, rec model.SourceRecord, body []byte, get PartSource) ([]source.Part, error) {
	var parts []source.Part
	seen := map[string]bool{}
	for range maxPartRounds {
		urls, err := b.Parts(rec, body, parts)
		if err != nil {
			return nil, err
		}
		var fresh []string
		for _, u := range urls {
			if !seen[u] {
				seen[u] = true
				fresh = append(fresh, u)
			}
		}
		if len(fresh) == 0 {
			break
		}
		for _, u := range fresh {
			if get == nil {
				break
			}
			r, err := get(ctx, u)
			if err != nil {
				if ctx.Err() != nil {
					return nil, ctx.Err()
				}
				in.Log.Warn("part unavailable", "url", u, "for", rec.URL, "err", err)
				continue
			}
			parts = append(parts, source.Part{Record: r.Record, Body: r.Body})
		}
	}
	return parts, nil
}

// Process parses a stored record with adapter a and saves the result.
// A parse_run row is written whether parsing succeeds or fails. get supplies
// the extra parts a source.Bundler asks for; nil means none are available.
func (in *Ingester) Process(ctx context.Context, a source.Adapter, rec model.SourceRecord, body []byte, q source.DiscoverQuery, get PartSource) (*Outcome, error) {
	st, err := in.prepare(ctx, a)
	if err != nil {
		return nil, err
	}
	out := &Outcome{Record: rec, Kind: source.PageKind(rec.PageKind)}
	run := model.ParseRun{SourceRecordID: rec.ID, AdapterID: a.Info().ID, ParserVersion: a.ParserVersion(), RanAt: time.Now()}

	var res *source.Result
	var perr error
	if b, ok := a.(source.Bundler); ok {
		var parts []source.Part
		parts, perr = in.gather(ctx, b, rec, body, get)
		if errors.Is(perr, context.Canceled) {
			return out, perr
		}
		if perr == nil {
			res, perr = b.ParseBundle(rec, body, parts, q)
		}
	} else {
		res, perr = a.Parse(rec, body, q)
	}
	if perr == nil {
		perr = in.save(ctx, a, st, res, out)
	}
	if perr != nil {
		run.Error = perr.Error()
	}
	if err := in.Store.InsertParseRun(ctx, &run); err != nil {
		return out, errors.Join(perr, err)
	}
	if perr != nil {
		return out, fmt.Errorf("parse %s: %w", rec.URL, perr)
	}
	out.Links = res.Links
	return out, nil
}

func (in *Ingester) save(ctx context.Context, a source.Adapter, st *adapterState, res *source.Result, out *Outcome) error {
	for i := range res.Documents {
		g := &res.Documents[i]
		g.Document.JurisdictionID = st.jurisdiction.ID
		g.Document.AdapterID = a.Info().ID
		unresolved, err := in.resolve(ctx, a, st, g)
		if err != nil {
			return err
		}
		out.Unresolved = append(out.Unresolved, unresolved...)
		if err := in.Store.SaveDocument(ctx, g); err != nil {
			return fmt.Errorf("save %s: %w", g.Document.ExternalID, err)
		}
		out.Documents = append(out.Documents, g.Document.ID)
		in.Log.Info("saved document", "id", g.Document.ExternalID, "events", len(g.Events), "unresolved", len(unresolved))
	}
	if len(res.Catalog) > 0 {
		for i := range res.Catalog {
			res.Catalog[i].AdapterID = a.Info().ID
			res.Catalog[i].SourceRecordID = out.Record.ID
		}
		if err := in.Store.UpsertCatalog(ctx, res.Catalog); err != nil {
			return fmt.Errorf("save catalog: %w", err)
		}
		out.Catalog += len(res.Catalog)
	}
	for i := range res.Agendas {
		g := &res.Agendas[i]
		body, err := in.body(ctx, a, st, g.BodyName)
		if err != nil {
			return err
		}
		for j := range g.Sessions {
			g.Sessions[j].Meeting.BodyID = body.ID
		}
		if err := in.Store.SaveAgenda(ctx, g); err != nil {
			return fmt.Errorf("save agenda %s: %w", g.URL, err)
		}
		out.Agendas++
	}
	for _, b := range res.Testimony {
		docID, err := model.ID(0), store.ErrNotFound
		if b.DocumentExternalID != "" {
			docID, err = in.Store.DocumentIDByExternal(ctx, a.Info().ID, b.DocumentExternalID)
		}
		if errors.Is(err, store.ErrNotFound) && b.DocumentURL != "" {
			docID, err = in.Store.DocumentIDByURL(ctx, a.Info().ID, b.DocumentURL)
		}
		if errors.Is(err, store.ErrNotFound) {
			in.Log.Warn("testimony for unknown document; fetch the document first", "document", firstNonEmpty(b.DocumentExternalID, b.DocumentURL))
			continue
		}
		if err != nil {
			return err
		}
		if in.Classifier != nil {
			for i := range b.Items {
				b.Items[i].ClassifiedBy = in.Classifier.Apply(&b.Items[i]).By
			}
		}
		if err := in.Store.ReplaceTestimony(ctx, docID, out.Record.URL, b.Items); err != nil {
			return err
		}
		out.Testimony += len(b.Items)
	}
	return nil
}

// SeedRosters stores every adapter's jurisdiction and roster, as a crawl
// does before its first page.
func (in *Ingester) SeedRosters(ctx context.Context) error {
	for _, a := range in.Registry.All() {
		if _, err := in.prepare(ctx, a); err != nil {
			return fmt.Errorf("%s: %w", a.Info().ID, err)
		}
	}
	return nil
}

// prepare stores the adapter's jurisdiction and roster once per run.
func (in *Ingester) prepare(ctx context.Context, a source.Adapter) (*adapterState, error) {
	id := a.Info().ID
	if st, ok := in.setup[id]; ok {
		return st, nil
	}
	st := &adapterState{jurisdiction: a.Info().Jurisdiction, bodies: map[string]model.Body{}}
	if err := in.Store.EnsureJurisdiction(ctx, &st.jurisdiction); err != nil {
		return nil, err
	}
	in.setup[id] = st
	if r, ok := a.(source.Rostered); ok {
		entries, err := r.Roster()
		if err != nil {
			return nil, fmt.Errorf("roster: %w", err)
		}
		for _, e := range entries {
			if err := in.seedRosterEntry(ctx, a, st, e); err != nil {
				return nil, fmt.Errorf("roster %s: %w", e.Name, err)
			}
		}
	}
	return st, nil
}

func (in *Ingester) seedRosterEntry(ctx context.Context, a source.Adapter, st *adapterState, e source.RosterEntry) error {
	body, err := in.body(ctx, a, st, e.Body)
	if err != nil {
		return err
	}
	p := model.Person{DisplayName: e.Name, SortName: e.SortName}
	if err := in.Store.EnsurePerson(ctx, &p); err != nil {
		return err
	}
	start, end := parseDate(e.Start), parseDate(e.End)
	if err := in.Store.AddMembership(ctx, model.Membership{PersonID: p.ID, BodyID: body.ID, Role: e.Role, District: e.District, Start: start, End: end}); err != nil {
		return err
	}
	for _, alias := range append([]string{e.Name}, e.Aliases...) {
		if err := in.Store.AddAlias(ctx, model.PersonAlias{PersonID: p.ID, BodyID: body.ID, Alias: alias, ValidFrom: start, ValidTo: end}); err != nil {
			return err
		}
	}
	delete(in.aliasCache, body.ID) // reload on next use
	if e.Page != "" {
		if err := in.Store.SetPhotoPage(ctx, p.ID, e.Page, e.PhotoCredit); err != nil {
			return err
		}
	}
	return nil
}

func parseDate(s string) model.Date {
	d, _ := model.ParseDate(s)
	return d
}

// body finds or creates the body a source names.
func (in *Ingester) body(ctx context.Context, a source.Adapter, st *adapterState, name string) (model.Body, error) {
	if b, ok := st.bodies[name]; ok {
		return b, nil
	}
	spec := source.BodySpec{Name: name, Slug: slugify(name)}
	if r, ok := a.(source.BodyResolver); ok {
		spec = r.ResolveBody(name)
	}
	b := model.Body{JurisdictionID: st.jurisdiction.ID, Slug: spec.Slug, Name: spec.Name, Kind: spec.Kind}
	if spec.ParentName != "" && spec.ParentName != name {
		parent, err := in.body(ctx, a, st, spec.ParentName)
		if err != nil {
			return b, err
		}
		b.ParentID = parent.ID
	}
	if err := in.Store.EnsureBody(ctx, &b); err != nil {
		return b, err
	}
	st.bodies[name] = b
	return b, nil
}

func slugify(s string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(s) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			dash = false
		} else if !dash && b.Len() > 0 {
			b.WriteByte('-')
			dash = true
		}
	}
	return strings.TrimSuffix(b.String(), "-")
}

func firstNonEmpty(ss ...string) string {
	for _, s := range ss {
		if s != "" {
			return s
		}
	}
	return ""
}
