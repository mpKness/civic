# civic: ingestion core design

Approved 2026-12-03. Changes made during implementation are noted inline.

Grounded in the live 2026-312 page (ordinance 192251). Things that page taught me that shaped the model:

- Vote lines name councilors by **surname only** ("Aye (6): Green, Avalos, Kanal, ..."), so people need alias resolution scoped to a body and date.
- Motions reference amendments by **label** ("Green/Pirtle-Guiney/Kanal/Clark/Koyama Lane 2", "Novick 4"), and the Amendments list carries a status in its link text ("Approved", "Withdrawn", "Approved and failed").
- One agenda appearance can hold **several motions**, each with its own tally, plus procedural notes ("requested to divide the question").
- Agenda link URLs don't match the displayed dates (Sept 24 links to `/agenda/2026/9/23`), so the meeting date comes from the link text and the URL is just a reference.
- Documents carry **several identifiers** (document number 2026-312, ordinance number 192251; canonical URL `/ordinance/passed/192251`).
- "Written testimony" for 2026-312 is a single **70 MB PDF**, so raw blobs belong on disk, not inside SQLite.

---

## 1. Project layout

```
civic/
  cmd/civic/                 CLI entry point: fetch, crawl, show (stdlib flag, one subcommand per file)
  internal/model/            core types. No city-specific fields or logic.
  internal/store/            SQLite access (modernc.org/sqlite), embedded SQL migrations
    migrations/0001_init.sql
  internal/rawstore/         content-addressed blob store on disk: data/raw/ab/cd/<sha256>
  internal/fetch/            the only code that touches the network: User-Agent, per-host rate
                             limit, robots.txt, conditional GET, cache. Every response is saved as a SourceRecord.
  internal/source/           SourceAdapter interface + registry (URL -> adapter)
  internal/source/portland/  Portland council adapter (pure parsing, no HTTP)
    testdata/                saved HTML fixtures (2026-312 page, index pages)
  internal/ingest/           orchestration: seeds -> fetch -> parse -> resolve people -> upsert
  internal/privacy/          display policy for testimony names (the privacy hook)
  docs/DESIGN.md
```

Fetching and parsing never mix: adapters receive a stored `SourceRecord` and return plain data. That means any record can be re-parsed later (`civic reparse`) without touching the network, and parser tests run entirely on fixtures.

## 2. Data model

Every fact row carries `source_record_id` (the raw page it was parsed from). External identity is always `(adapter_id, external_id)` so two cities can't collide.

| Entity | Key fields | Notes |
|---|---|---|
| **Jurisdiction** | id, name, kind (city, county, regional, state) | Portland, later Multnomah, Metro, Oregon. Small but saves pain later. |
| **Body** | id, jurisdiction_id, name, kind (council, committee, chamber, board), parent_body_id | "City Council", and its committees as children. |
| **Person** | id, display_name, sort_name | Elected officials and staff who move or vote. |
| **PersonAlias** | person_id, body_id, alias, valid_from, valid_to | "Green" within Portland City Council, 2025 onward. Votes resolve through this. |
| **Membership** | person_id, body_id, role, district, start, end | Who sat on which body, when. Seeded from a small roster file. |
| **Meeting** | id, body_id, starts_at, kind (regular, special, work session), agenda_url, external_id, status | Created from document history rows and from agenda pages (one row per agenda session, external_id = the session's id). |
| **AgendaItem** | id, meeting_id, agenda_url, external_id, seq, number, section, document_url, document_number, title, doc_type, time_requested, note, disposition | One item of a fetched agenda, in agenda order. Names its document by number/URL so upcoming items show before the document is fetched; replaced whole when the agenda is refetched. |
| **Document** | id, jurisdiction_id, adapter_id, external_id, doc_type, title, status, status_raw, introduced_by_text, introduced_by_person_id, department, canonical_url | `status` is a small normalized enum; `status_raw` keeps the city's wording. |
| **DocumentIdentifier** | document_id, scheme, value | `document_number=2026-312`, `ordinance_number=192251`; later `bill=HB 2001`. |
| **DocumentEvent** | id, document_id, meeting_id, body_id, occurred_on, seq, agenda_item_ref, action, action_raw, notes_raw | One row in "Document history". `action` enum (introduced, continued, amended, passed_to_second_reading, passed, failed, referred, withdrawn, other) plus the raw text. |
| **Motion** | id, event_id, seq, kind (amend, adopt, refer, substitute, other), text_raw, amendment_label, amendment_id, mover/seconder (raw name + person_id), result (passed, failed, withdrawn, not_called, or empty) | Several per event. `result` is only set when the source states it; civic never infers an outcome from a tally. |
| **RollCall** | id, event_id, motion_id (nullable), seq, question_raw, result | *Added during implementation.* One motion can have several recorded votes (2026-312's Oct 1 motion was divided into two votes), and a final-passage vote may have no motion at all. |
| **Vote** | roll_call_id, person_id, value (yes, no, abstain, absent, recused, excused), value_raw, name_raw | `name_raw` is kept even after resolution, so a bad alias match is fixable. |
| **Amendment** | id, document_id, label, status_raw, status, offered_on, file_id | "Novick 4". Motions link to it by label. |
| **DocumentFile** | id, document_id, kind (text, exhibit, amendment, presentation, testimony_list, written_testimony, supplemental, other), label, url, size_text, fetched_record_id | Links found on the page. `fetched_record_id` is set once the PDF itself is downloaded. |
| **Testimony** | id, document_id, event_id, submitter_name, organization, submitter_kind (individual, organization, official, unknown), position (support, oppose, support_with_changes, neutral, other), position_raw, comment, submitted_at, channel (written, oral, list) | Stored exactly as given. See privacy below. |
| **Issue** | id, slug, title, summary | Curated. Summary is human-written and must stay descriptive. |
| **IssueDocument** | issue_id, document_id, relation_note | e.g. 2026-311 and 2026-312 both under "Critical Energy Infrastructure Hub fuel storage". |
| **SourceRecord** | id, url, final_url, fetched_at, http_status, content_type, sha256, size, etag, last_modified, adapter_id, page_kind | Body lives in `rawstore` under its sha256 (dedupes identical refetches). |
| **ParseRun** | id, source_record_id, adapter_id, parser_version, ran_at, error | Lets us find everything parsed by an old parser and re-run it. |

**Re-parse rule:** parsing a document page replaces all facts derived from that document in one transaction (delete then insert, keyed by document). Parsers are idempotent and a site redesign means a new parser version plus `civic reparse`.

**Neutrality:** the schema only records actions, motions, tallies and stated positions. There is no "side" or "faction" field and no derived characterization. Positions on testimony are the submitter's own checkbox value.

**Privacy hook:** `internal/privacy` defines

```go
type Policy interface {
    // DisplayName returns what may be shown publicly for a testimony submitter.
    DisplayName(t model.Testimony) (name string, shown bool)
}
```

Default policy: organizations and officials are shown; individuals and `unknown` are shown as "Individual" (unknown is treated as private). The store keeps the full record; only presentation goes through the policy. The CLI uses it too, with a `--show-private` flag for local admin use.

**Classification:** `privacy.Classifier` fills in `submitter_kind` (and `organization`) at parse time when the source didn't say, and records how in `testimony.classified_by` (`source`, `rule` or `override`). The rules only call a name an organization when it carries a clear marker; "Person, Organization" becomes an individual with that organization, so only the group is shown; anything ambiguous stays an individual. Manual corrections come from the built-in `overrides.json` plus `<data>/testimony-overrides.json` and win over rules. Changing either needs `civic reparse`. The web API sends individuals only as counts per position, or as the group they named, so withheld names never reach the browser.

## 3. SourceAdapter interface

Adapters are pure: they plan URLs and parse records. The ingester owns all HTTP through `fetch`, which enforces politeness for every adapter at once.

```go
package source

type PageKind string // adapter-defined: "document", "document_index", "testimony", "agenda", "pdf"

type Info struct {
    ID           string            // "portland-council"
    Name         string
    Jurisdiction model.Jurisdiction
    Hosts        []string          // hosts this adapter may fetch from
}

type DiscoverQuery struct {
    Since, Until time.Time
}

type Adapter interface {
    Info() Info
    // Classify says whether a URL belongs to this adapter and what kind of page it is.
    Classify(u *url.URL) (PageKind, bool)
    // Seeds returns the first URLs to fetch for a crawl (e.g. filtered index pages).
    Seeds(q DiscoverQuery) ([]string, error)
    // Parse turns one stored record into model data plus links to follow. No network access.
    Parse(rec *model.SourceRecord, body []byte) (*Result, error)
    ParserVersion() string
}

type Result struct {
    Documents []DocumentBundle // document + identifiers + events/motions/votes + amendments + files
    Testimony []TestimonyBundle
    Links     []Link           // next index page, document pages, testimony pages, PDFs
}

type Link struct {
    URL      string
    Kind     PageKind
    Follow   bool   // crawl should fetch it now (vs. just record it, e.g. a 70 MB PDF)
}
```

People and bodies come back as references (`PersonRef{NameRaw, Body, On}`), and the ingester resolves them against `PersonAlias`. Unresolved names are stored with `person_id` null and listed by `civic doctor` so I never silently guess.

This shape also covers the later sources: Legistar and the Oregon Legislature OData API become adapters whose `Seeds` return API URLs and whose `Parse` reads JSON.

Added for Metro Council (Legistar, 2026-12-17): an API often needs several responses for one document (a Legistar matter, its histories, attachments, sponsors and one vote list per decided history). An adapter can also implement `Bundler`:

```go
type Bundler interface {
    // Parts lists the extra URLs rec needs, given the parts gathered so far
    // (called again until it asks for nothing new, at most 4 rounds).
    Parts(rec *model.SourceRecord, body []byte, have []Part) ([]string, error)
    ParseBundle(rec *model.SourceRecord, body []byte, parts []Part, q DiscoverQuery) (*Result, error)
}
```

The ingester fetches parts through the normal fetcher during a crawl (cache, robots.txt and delays apply, and every part is stored as its own source record), and from stored records during `reparse`, so reparsing stays offline. `Info.Accept` sets the Accept header (Legistar answers XML without `application/json`). Each top-level council body is scoped by its jurisdiction: the API takes `?council=<body slug>`.

## 4. Fetching and politeness

- User-Agent: `civic/0.1 (+<contact URL>)`
- Per-host minimum interval, default 2 s, plus jitter. One request at a time per host.
- robots.txt fetched and cached per host (24 h), checked before every request. Disallowed means skipped and logged.
- Cache: a URL fetched within its TTL (default 24 h for pages, forever for PDFs) is served from the store. Otherwise a conditional GET with ETag / If-Modified-Since. `--refresh` bypasses.
- Listing rows are kept in `document_catalog` (number, final number, title, URL, date) whenever a listing page is parsed; `civic catalog` walks every listing page once. Keyed by document number, since a document's URL changes when it passes; an older fetch never overwrites a newer one.
- References: document parsing records mentions of ordinance, resolution and document numbers and City Code titles/chapters/sections (from page text, links to other council documents, and eFiles archive links whose text is a number) in `document_reference`, with the sentence as evidence. Targets are matched at query time against stored identifiers, then the catalog; anything else is unmatched, never guessed.
- Links: `document_link` holds typed links (cites, amends, replaces, repeals, related, companion) with status suggested/approved/rejected, origin (reference, similar, manual), evidence and score. `internal/linking` recomputes suggestions after each crawl and reparse: cites from resolved references (boilerplate cited by ≥10 documents and ≥5% of all is skipped), related from IDF-weighted title similarity, shared code chapters/citations, shared meetings, bureau and sponsor. One row per pair whatever its status, so rejected pairs stay rejected; links to a listed number move onto the document once it is stored.
- Issues: `issue` gains status (suggested/approved/rejected), origin, evidence and a signature (sorted member ids) so rejected groups aren't re-suggested; `issue_document` gains status so documents can be suggested for, or rejected from, an approved issue. `internal/linking` groups documents connected by approved non-cites links and title-based related suggestions (2 to 10 documents) and proposes a title from the longest shared proper name, else phrase.
- Issue searches: `issue_search` holds the searches an Issue watches. A search suggests only documents with an id above its `after_id` (the newest document when it was saved), so it never offers back older results; reparsing keeps ids. Results on the page that the admin left unticked are also stored as rejected members, so links don't suggest them either. `internal/linking/searches.go` runs them inside the same sync as link-based additions, and `issue_document.search_id` records which search made a suggestion so turning one off withdraws only its own. Topic rules live in `internal/topic` because both the web list and the suggester need them.
- PDFs are recorded as links but only downloaded on request (`civic fetch <pdf-url>` or `--with-files`), given sizes like 70 MB.

## 5. Dependencies

- `modernc.org/sqlite`: pure-Go SQLite, no cgo, so the binary is static and the container image can be distroless.
- `github.com/PuerkitoBio/goquery`: jQuery-style selectors over `golang.org/x/net/html`. The standard way to scrape HTML in Go.
- `github.com/temoto/robotstxt`: small, widely used robots.txt parser. (Alternative: I write a ~100-line one; I'd rather not get this subtly wrong.)

Everything else is stdlib: `flag` for the CLI, `embed` for migrations, `log/slog`, `crypto/sha256`, a hand-rolled rate limiter.

## 6. CLI (first session)

```
civic fetch <url> [--refresh]        fetch one page, store raw, parse, print a summary
civic crawl --since 2026-01-01 [--until ...] [--with-files]
civic show <doc-number>              document, identifiers, history with motions and votes, files
civic reparse [--adapter X]          re-run parsers over stored records (cheap, offline)
```

Global flags: `--db data/civic.db`, `--data data/`.

## 7. Build order (each step its own commit with tests)

1. Module skeleton, model types, SQLite migrations, store round-trip tests.
2. rawstore + fetch (UA, rate limit, robots, cache) with `httptest` tests.
3. Portland document-page parser against the saved 2026-312 fixture (title, identifiers, status, history, motions, tallies, amendments, files).
4. Ingest + person alias resolution, `civic fetch` and `civic show`.
5. Documents index parser + pagination fixtures, `civic crawl`.
6. Testimony page parser (HTML case first; PDF testimony recorded as a file, parsed later).

---

## Implementation notes (2026-12-03)

- **Crawl window.** Portland's index has no date filter. `/council/documents` lists current items by meeting date (plus unscheduled ones, which are always included). `/council/documents/past` lists finally-acted documents newest first by date of final disposition; the crawl stops paging once a page reaches before `--since`.
- **Roll calls.** Motions and recorded votes are separate (`roll_call` table), because a divided question gives one motion two votes, and a final-passage vote has no motion. Motion and roll-call results are stored only when the page states them ("Motion failed to pass", "Vote not called", "Motion withdrawn"); a tally alone never becomes a result.
- **Testimony.** The web listing has a single "Name" field, so people and organizations can't be told apart from the source. Names are stored as given, and `privacy.Classifier` decides the kind (see the privacy hook above); `civic names` lists the decisions for review. Comments are stored as shown in the listing (cut off after a few lines); the full-entry page is recorded as a link, not fetched. Many documents publish testimony only as one large PDF, listed under Files.
- **Committees.** Bodies come from the history rows. Names containing "Committee" are stored as committees under City Council, and vote names in committees resolve through the council roster.
- **Dependencies.** `modernc.org/sqlite` v1.46.1 and `goquery` v1.11.0 are pinned to the newest releases that still support Go 1.24; later releases need Go 1.25 or 1.26.
- **Deployment (changed 2026-12-04).** The target is a cloud container, not a Raspberry Pi. The Dockerfile builds a static binary onto `distroless/static:nonroot`; state lives in the `/data` volume. Crawls run as scheduled one-off jobs against that volume. If several instances ever need to share data, the store would move to a server database; the `store` package is the only code that would change.
