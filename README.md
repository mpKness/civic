# civic

A free, public tool for following local government: one issue across every
meeting, motion and vote, with a source for every claim.

Status: early development. This repository currently holds the ingestion
core, source adapters for Portland City Council and Metro Council, and a web UI
(`civic serve`) for browsing them. See
[docs/DESIGN.md](docs/DESIGN.md) for the data model and adapter interface.

## Try it locally

These steps work on Linux, macOS, or Windows with WSL2. Pick Docker or Go;
you don't need both.

### 1. Get the code

The repository is private, so clone it with your GitHub credentials (the
`gh` CLI or an SSH key):

```sh
gh repo clone mpKness/civic        # or: git clone git@github.com:mpKness/civic.git
cd civic
```

### 2a. Run with Docker

Needs Docker Desktop, or Docker Engine inside WSL2.

```sh
docker build -t civic .
alias civic='docker run --rm -v civic-data:/data civic'
```

Your data lives in the Docker volume `civic-data` and survives between runs.

To update and start the web UI in one step, run the script from the repository:

```sh
scripts/run-local.sh              # git pull, docker build, serve on http://localhost:8080
scripts/run-local.sh --reparse    # also re-run the parsers first (after pulling parser changes)
scripts/run-local.sh --setup      # reparse and build the catalog first (about 15 minutes, needed once)
```

`--help` lists the rest (`--no-pull`, `--no-build`, `--port N`). Stop a running
crawl before using `--reparse` or `--setup`.

The first time, the script asks you to choose an admin password (typed
twice, hidden) and keeps only its hash, in `.civic-admin-hash` in the
repository folder (ignored by git). Sign in with it by clicking "Portland City
Council" at the right of the header (it is a link on purpose, styled as plain
text; shown on wide screens), or go to `/login` directly. To change it, run
`scripts/run-local.sh --set-password`.

### 2b. Or run with Go

Needs Go 1.24 or newer (`go version`).

```sh
go build -o civic ./cmd/civic
alias civic="$PWD/civic"
go test ./...                      # optional, takes a few seconds
```

Your data lives in `./data` in whatever folder you run `civic` from
(`civic.db` plus `raw/`, every page fetched).

### 3. Fetch one document and look at it

```sh
civic fetch https://www.portland.gov/council/documents/ordinance/title-17-bulk-fuel-terminal-capacity-reduction-regulations
civic show 2026-312                # same document: civic show 192251
```

`show` prints the title, status, sponsor, every meeting it came up at, each
motion with mover and seconder, each roll call, amendments, file links, and
the ordinances, resolutions, documents and City Code chapters it cites (each
with its sentence, and whether it matches a stored or listed document), plus
the stored documents that cite it.

### 4. Crawl a recent week

```sh
civic -v crawl --since 2026-11-25
```

Requests are spaced 2+ seconds apart, so a week of documents (about 40, with
their testimony pages) takes roughly 5 to 10 minutes the first time and much
less on a re-run, because pages are cached for 24 hours. For a quick try, add
`--limit 5 --no-testimony` (under a minute); some documents have hundreds of
testimony entries spread over many pages. When it finishes, run `civic show <doc-number>` for any document
it listed; its testimony summary appears at the bottom.

### 4b. Build the document catalog (once)

```sh
civic catalog              # every page of the council listings, about 15 minutes
civic catalog 192171       # look up an ordinance, resolution or document number
```

`catalog` walks every page of portland.gov's document listings (back to 2021)
and records each listed document's number, title, URL and date, without
fetching its page. The catalog itself is about 1 MB in the database; the
listing pages are cached in the raw store like every fetched page (about
32 MB for all 171). References between documents can
then resolve to documents that haven't been crawled yet. Run it once; regular
crawls keep the newest entries current.

### 4c. Review suggested links

```sh
civic links                          # suggestions, best first, with evidence
civic links approve 12 --kind companion
civic links reject 15
```

After every crawl (and `reparse`), civic suggests links between documents:
**cites** when a document's text names another document that is stored or
listed in the catalog, and **related** when two documents look like parts of
one effort (distinctive title words, the same code chapters or citations,
heard at the same meetings, same bureau and sponsor). Companion ordinances
rarely cite each other, so the second kind is how they are found. Nothing is
linked until you approve it; you can change the type while approving
(cites, amends, replaces, repeals, related, companion), and a rejected
suggestion is never made again. References that match no known document are
listed by `civic show` as unmatched, never guessed. `civic links suggest`
reruns the suggestions by hand.

Issues group documents on one matter. Strongly linked documents (approved
links other than citations, and related suggestions resting on shared
title words) are suggested as an issue with a proposed title, such as
"Critical Energy Infrastructure Hub" for 2026-311 and 2026-312. If some of
them already belong to an approved issue, the others are suggested as
additions to it. Nothing is shown on a document until approved.

```sh
civic issues                              # suggested and approved issues
civic issues approve 7 --title "CEI Hub fuel storage"
civic issues reject 2
civic issues show critical-energy-infrastructure-hub   # timeline of every document's history
```

### 5. Open the web UI

```sh
docker run --rm -p 127.0.0.1:8080:8080 -v civic-data:/data civic serve   # Docker
civic serve                                                             # Go (after building the UI, see below)
```

Then open http://localhost:8080. Everyone can read Documents, Issues,
Meetings and Councilors without signing in. Crawls, Review and Status are
for the admin: set an admin password (see [Admin sign-in](#admin-sign-in))
and sign in from the link at the bottom of any page.

The Documents page lists everything in the
database with search and filters; click a document for its full history,
roll calls, amendments, files and testimony summary. Names of private
individuals in testimony are withheld, as in `civic show`.

Search covers every word of each document's page, not just titles:
`"exact words"`, `OR` and `-word` work, and word endings match (parks finds
park and parking). Best matches come first, with the matching passage
shown. Below the results, **Related** lists documents connected to them
without using the same words (citations either way, approved links, shared
approved Issues). **Follow this search** saves the search in the visitor's
browser (no account; the server stores nothing), and the home page then
shows how many new documents match each followed search. The page text is
indexed when pages are parsed, so after upgrading run `civic reparse` once
(`scripts/run-local.sh --reparse`); until then search covers titles,
numbers, bureaus, sponsors and summaries.

Signed in, **Make an Issue** on any search turns results into an Issue: tick
the documents that belong, then name it or add them to an existing Issue.
The Issue can keep watching the search. After each crawl, documents added
since that match its words (and topic, type, area and council, but not
status or dates) are suggested for it, at most 50 at a time, and none joins
until you add it. Edit the words or turn a search off on the Issue's page.

The Review page lists documents suggested for your Issues, suggested issues
and links: rename and approve an issue, or pick a link's type and approve it. Approved issues get a page
under Issues with a timeline of every document's history, and each
document page shows its related documents and what its text cites.

The Crawls page starts a crawl (same options as `civic crawl`), shows its
progress live, and can stop it. One crawl runs at a time, it keeps going if
you close the page, and the history lists every crawl, including ones run
from the command line. Press Ctrl-C to stop the server; a running crawl is
stopped and recorded as cancelled.

### 5b. Turn on "Find your district" (optional)

```sh
docker run --rm -v civic-data:/data civic boundaries   # Docker
civic boundaries                                        # Go
```

This downloads public boundary layers once into `<data>/boundaries.json`
(a few MB): Portland's four City Council districts from PortlandMaps open
data, and neighborhoods, city limits, county, Metro Council districts and
ZIP codes from Oregon Metro's RLIS open data. None needs an API key. Run it
again now and then to pick up boundary changes; a running server uses the
new file on its next lookup.

The Councilors page then shows a "Find your district" card. When a visitor
presses "Use my location", their browser asks for permission; the location
(rounded to about 10 m) is sent once to this server, matched against the
local boundaries, and forgotten. It is not stored, not logged, and not sent
to any other site. Browsers only share location over HTTPS or on localhost.

To use other layers, pass `--layers layers.json`: a JSON list like
`[{"id":"council_district","label":"Portland City Council district","url":"https://.../MapServer/1413","name_fields":["DISTRICT"],"number":true,"attribution":"City of Portland"}]`.
Any ArcGIS REST layer that answers `/query?f=geojson` works.

### 5c. Link documents to areas of the city (optional)

Every parse records the places a document's page names: street addresses,
streets, tax lot numbers, the city's official neighborhoods, named areas
(Central Eastside, CEI Hub, a TIF district...), council districts, and
"citywide". Appointments and public communications are skipped, since the
places there are where people live. After every crawl, and on demand,
civic turns those into suggestions:

```sh
civic places suggest      # look addresses up, place them, refresh suggestions
civic places              # list suggestions; approve <id> / reject <id>
```

Named neighborhoods, areas and districts are suggested as written. Street
addresses are looked up once with the free US Census geocoder (no key; the
answer is kept in the database, so each address is asked about only once)
and matched against the boundaries from `civic boundaries` to get their
council district and neighborhood. Without boundaries, only named places are
suggested. Set `CIVIC_GEOCODER=off` to never look addresses up; `--offline`
does the same for one run, and `civic reparse` always runs offline.

Approve or reject suggestions on the Review page's Places tab or on the
document page. Approved areas show on the document ("Where in the city"), in
the Documents page's area filter, and as "Documents about District N" on
councilor pages. Rejected suggestions are never made again.

### 6. Reset

```sh
docker volume rm civic-data        # Docker
rm -rf data                        # Go
```

### Troubleshooting

- `no document "…" in the database`: run `civic fetch <url>` or a crawl first.
- `disallowed by robots.txt` or repeated `retrying` warnings: the site is
  refusing or rate-limiting; wait and run again. Cached pages are not refetched.
- `open database … (is the data directory writable?)`: with Go, run from a
  folder you can write to, or pass `--data /some/writable/dir`.

## Build

Requires Go 1.24 or newer. No cgo: SQLite is the pure-Go `modernc.org/sqlite`.

```sh
go build -o civic ./cmd/civic
go test ./...
```

The web UI is a Svelte app in `ui/`. Its build output goes to
`internal/web/dist/` and is embedded in the binary, so build it before
`go build` (needs Node 22 or newer). Without it, `civic serve` still serves
the JSON API and shows a "UI not built" page.

```sh
(cd ui && npm ci && npm run build)
go build -o civic ./cmd/civic
```

For UI work, run `civic serve` (it listens on 127.0.0.1:8080) and, in another
terminal, `cd ui && npm run dev`: Vite serves the app with live reload on
http://localhost:5173 and forwards `/api` to `civic serve`.

### Web API

`civic serve` answers JSON under `/api`:

- `GET /api/week?start=YYYY-MM-DD`: one week at a glance (Monday to Sunday, this week by default): meetings with outcome counts, decisions with plain outcomes and tallies, close votes, new documents, topics and the next meeting. Outcomes come from recorded actions, never from the tally
- `GET /api/documents?q=&status=&type=&since=&until=&view=&topic=&limit=&offset=`: list, most recent activity first, each with a topic, emergency flag, "what it does" summary, main tally and next scheduled date; `view=upcoming|emergency|close` and `topic=housing` (see `/api/facets`) narrow it
- `GET /api/photos/{slug}`: a councilor's stored headshot (404 when there is none)
- `GET /api/documents/{number}`: one document by document or ordinance number, with history, roll calls, amendments, files, testimony (names filtered by the privacy policy), its approved links (and suggested ones for the admin), and the references in its text (stored, listed, unmatched or code)
- `GET /api/links?status=suggested|approved|rejected|all&limit=&offset=`: links between documents, best suggestions first, with counts by status (anything but `approved` needs the admin)
- `GET /api/issues?status=suggested|approved|all`: issues with their documents and date range; `GET /api/issues/{slug}` adds a timeline of every document's history. Signed out, only approved issues and their approved documents are returned
- `POST /api/issues` with `{"title":"...","documents":["2026-311"]}`: make an approved issue; `POST /api/issues/{id}` with `{"status":"approved"|"rejected","title":"...","summary":"..."}`: decide, rename or summarize; `POST /api/issues/{id}/documents` with `{"number":"2026-312","status":"approved"|"rejected"}`: add, approve or remove a document; `POST /api/issues/{id}/merge` with `{"from":12}`; `POST /api/issues/{id}/delete`
- `POST /api/links/{id}` with `{"status":"approved","kind":"companion"}`: approve, reject (or `suggested` to undo) a link, optionally changing its type (cites, amends, replaces, repeals, related, companion)
- `GET /api/areas?status=suggested|approved|rejected|all`: document-to-area links (only `approved` is public); `POST /api/areas/{id}` with `{"status":"approved"|"rejected"|"suggested"}`: decide one
- `GET /api/documents?area=council_district:3` (or `neighborhood:Cully`, `area:Central Eastside`, `citywide:Citywide`): documents with an approved link to that area
- `GET /api/councils`: the councils civic follows (Portland City Council, Metro Council), with their slug for `?council=`
- `?council=<slug>` on `/api/councilors`, `/api/insights`, `/api/documents`, `/api/facets`, `/api/meetings` and `/api/coverage` limits them to that council's jurisdiction (unknown slug: 400; none: every council)
- `GET /api/councilors`: everyone in the roster, with seat, term and number of recorded votes
- `GET /api/councilors/{slug}?since=&until=&q=`: one person's roll call votes, with counts of each vote value, motions moved and seconded, and how often their yes or no vote was on the side with more votes
- `GET /api/meetings?body=&since=&until=&limit=&offset=`: meetings (one body on one date), newest first
- `GET /api/meetings/{date}/{body}`: the documents heard at a meeting, with their motions and roll calls
- `GET /api/locate`: whether the district lookup is set up, and its layers; `GET /api/locate?lat=45.51&lon=-122.62`: the districts, neighborhood, city, county and ZIP containing that point (503 until `civic boundaries` has run). The point is not stored or logged
- `GET /api/facets`: statuses and document types present, and areas with approved documents, for filters
- `GET /api/config`: `{"readOnly": bool, "serverReadOnly": bool, "admin": bool, "loginEnabled": bool}` (`readOnly` is true when signed out)
- `POST /api/login` with `{"password":"..."}`: sign in as admin (sets the session cookie; 401 for a wrong password, 429 with `Retry-After` after too many tries); `POST /api/logout`: sign out
- `GET /api/status`: build, uptime, crawl health, record counts, pending reviews, storage use and a list of things needing attention (`"status": "ok"` or `"attention"`)
- `GET /healthz` (outside `/api`): `ok` with 200 when the database answers, 503 when it doesn't; point the container host's health check here
- `GET /api/crawls`: the running crawl, if any, and recent history
- `POST /api/crawls` with `{"since":"2026-11-01","until":"","limit":0,"testimony":true,"files":false,"refresh":false,"adapter":""}` (`adapter` picks one source; empty for all): start a crawl (409 if one is running)
- `GET /api/crawls/{id}`: one crawl; `POST /api/crawls/{id}/cancel`: stop it
- `GET /api/crawls/{id}/events`: live progress as server-sent events (`page` events, then `done`)

Marked admin: every `POST` except login and logout, `GET /api/status`,
every `/api/crawls` endpoint, and suggested links and issues. They answer 401
without an admin session (403 when no admin password is set).

Requests that change things must send the header `X-Civic: 1`, must be
same-origin, and must be addressed to localhost, a loopback address, or a
host named with `--allow-host`. That stops other web pages open in your
browser from starting crawls on a server running on your machine.

## Container

The image is a static binary on distroless (about 22 MB), runs as a non-root
user, and keeps its database and raw pages in the `/data` volume.

```sh
docker build --build-arg CIVIC_VERSION=$(git describe --always --dirty) -t civic .
docker run --rm civic version
docker run --rm -v civic-data:/data civic fetch https://www.portland.gov/council/documents/ordinance/title-17-bulk-fuel-terminal-capacity-reduction-regulations
docker run --rm -v civic-data:/data civic show 2026-312
docker run --rm -v civic-data:/data -e CIVIC_USER_AGENT="civic/0.1 (+https://your-contact-url)" civic crawl --since 2026-01-01
```

Or with Compose: `docker compose run --rm civic crawl --since 2026-01-01`, and
`docker compose up web` for the UI on http://localhost:8080.

The image sets `CIVIC_ADDR=:8080`. To run it under a host name other than
localhost, list that name with `--allow-host civic.example.org` (or
`CIVIC_ALLOW_HOSTS`), or the admin controls refuse changes. To turn off every
control that changes data, even for the admin, run `civic serve --read-only`
(or set `CIVIC_READ_ONLY=1`).

### Admin sign-in

The public reads everything without an account. One admin, who knows the
password, can also start and stop crawls, decide suggested links and Issues,
and see the Status page. The API enforces this, not just the UI.

To sign in, click "Portland City Council" at the right of the header (a
deliberately discreet link, shown on wide screens) or open `/login`.

Make a hash of the password and give it to `civic serve` as
`CIVIC_ADMIN_PASSWORD_HASH`:

```sh
docker run --rm -i civic hash-password     # type the password, then Enter (at least 12 characters)
# pbkdf2-sha256:600000:...:...
docker run --rm -p 127.0.0.1:8080:8080 -v civic-data:/data \
  -e CIVIC_ADMIN_PASSWORD_HASH='pbkdf2-sha256:600000:...:...' civic serve
```

The hash has no `$` signs, so it can go into a `.env` file, Compose file or
your host's secret settings as is. Keep it secret anyway. For quick local
runs, `CIVIC_ADMIN_PASSWORD` takes the password itself (civic warns about it).
With neither set, nobody can sign in and the admin pages are unavailable.

- Signing in sets an `HttpOnly`, `SameSite=Strict` cookie, marked `Secure`
  when the request came over HTTPS (directly or with
  `X-Forwarded-Proto: https` from your proxy). A sign-in lasts 30 days.
  Sessions live in memory, so restarting the server signs you out.
- Each client gets 5 sign-in attempts per 15 minutes, and all clients
  together about 10 a minute. Behind a proxy every request seems to come
  from the proxy, so pass `--client-ip-header X-Forwarded-For` (or
  `CIVIC_CLIENT_IP_HEADER`, or your host's header such as `Fly-Client-IP`)
  only when that proxy sets the header.
- `serve --show-private` only shows withheld testimony names to the signed-in
  admin; everyone else still gets them withheld.

`crawl` is a batch job: run it on a schedule (a cron job, Kubernetes CronJob,
Cloud Run job, ECS scheduled task) against the same persistent volume. SQLite
needs a real filesystem with working locks, so use a block volume or local
disk, not a network file share such as NFS or SMB.

## Use

```sh
civic fetch https://www.portland.gov/council/documents/ordinance/title-17-bulk-fuel-terminal-capacity-reduction-regulations
civic show 2026-312          # or by ordinance number: civic show 192251
civic crawl --since 2026-01-01
civic reparse                # re-run parsers over stored pages, no network
civic photos                 # fetch councilor headshots once (--refresh to fetch again)
civic names                  # testimony names and how each is shown publicly
civic serve                  # web UI on http://127.0.0.1:8080 (--addr :8080 to listen on all interfaces, --read-only to turn off crawl controls)
civic hash-password          # hash the admin password for CIVIC_ADMIN_PASSWORD_HASH
```

Everything goes in `./data` (override with `--data` or `CIVIC_DATA`):
`civic.db` (SQLite) and `raw/` (every fetched page, addressed by SHA-256).

`crawl` options: `--until`, `--no-testimony`, `--with-files` (downloads PDFs,
some are 70 MB), `--refresh`, `--limit N`, `--adapter ID` (only one source:
`portland-council` or `metro-council`; default every source). `show --show-private` and
`serve --show-private` display testimony names that are withheld by default
(in the web UI, only to the signed-in admin).

## Scraping politely

- Every request sends `--user-agent` (default `civic/0.1 (+https://github.com/mpKness/civic)`;
  set `CIVIC_USER_AGENT` to include your own contact URL).
- At least `--interval` (default 2s, minimum 1s) plus jitter between requests to a host.
- robots.txt is checked before every request.
- Pages are cached for 24 hours and revalidated with conditional GETs; files are kept forever.
- Dropped connections and 429/5xx responses are retried twice with backoff.
- Address lookups (US Census geocoder) go one at a time, at least 1s apart, each
  address once ever; lookups stop for the run after three failures in a row.

A crawl of one week of Portland documents (about 40 documents with their
testimony pages) takes about 6 minutes on first run.

## Testimony names

Testimony is stored exactly as submitted. What is shown publicly is decided
when a page is parsed:

- **Organizations and officials** are shown by name. A name counts as an
  organization only when it carries a clear marker (Inc, LLC, Association,
  Coalition, College, an acronym such as ACLU or 350PDX, ...).
- **"Person, Organization"** entries (also "Org / Person", "Person - Org")
  are treated as an individual who named a group: only the group is shown.
- **Everyone else** is an individual. Their names are withheld and they
  appear only as counts per position.

When the rules can't tell, the name is withheld; that is the safe mistake.
`civic names` lists every submitter name with how it will appear publicly
(`--kind organization` or `--by rule` to narrow it). To correct one, add it
to `<data>/testimony-overrides.json` (or `--testimony-overrides <file>`) and
run `civic reparse`:

```json
[
  {"name": "Pat Example Garden Design", "kind": "individual", "organization": "Garden Design"},
  {"name": "Meldel LLC", "kind": "organization"}
]
```

`kind` is `individual`, `organization` or `official`; names are matched
ignoring case and spacing. Overrides that apply to everyone belong in
`internal/privacy/overrides.json`, which is built in. That file is public,
so an override about a private person gives `"sha256"` instead of `"name"`:
the SHA-256 of the name lowercased with spaces collapsed, which
`civic names --hash "<name>"` prints.

## Metro Council

Metro's votes come from its public Legistar web API
(`https://webapi.legistar.com/v1/oregonmetro`), which returns JSON with a
named vote for each councilor. A Metro document is built from several API
responses (the matter, its history, attachments, sponsors and one vote list
per decided action); every response is stored, so `civic reparse` rebuilds it
offline. Backfill with:

```sh
civic crawl --since 2021-01-01 --adapter metro-council
```

That is roughly 640 meetings and a few thousand requests at 2 seconds each,
so a few hours the first time. The server running the crawl needs outbound
HTTPS to `webapi.legistar.com`. The roster (president and districts 1 to 6,
with past members) is in `internal/source/metro/roster.json`.

## Councilor photos

`civic photos` (also run after every crawl, for anyone still missing one)
fetches each Portland councilor's square headshot from their portland.gov
page, named under `page` in `internal/source/portland/roster.json`, and keeps
a copy in the database. The UI serves that copy from `/api/photos/{slug}`, so
visitors' browsers never contact portland.gov, and credits it ("Photo: City of
Portland", linking to the source page). Anyone without a photo is shown with
initials on their district's color; Metro has no headshots on its site yet.

## Updating the Portland roster

Vote lists name councilors by surname. `internal/source/portland/roster.json`
maps those names to people for each period of service. When council
membership changes, add the new members (and an `end` date for departing
ones). Names that match no one are stored unresolved and listed after
`fetch`, `crawl` and `reparse`; civic never guesses.
