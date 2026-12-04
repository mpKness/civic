# civic

A free, public tool for following local government: one issue across every
meeting, motion and vote, with a source for every claim.

Status: early development. This repository currently holds the ingestion
core and a source adapter for Portland City Council documents. See
[docs/DESIGN.md](docs/DESIGN.md) for the data model and adapter interface.

## Build

Requires Go 1.24 or newer. No cgo: SQLite is the pure-Go `modernc.org/sqlite`.

```sh
go build -o civic ./cmd/civic
go test ./...
```

## Container

The image is a static binary on distroless (about 22 MB), runs as a non-root
user, and keeps its database and raw pages in the `/data` volume.

```sh
docker build -t civic .
docker run --rm -v civic-data:/data civic fetch https://www.portland.gov/council/documents/ordinance/title-17-bulk-fuel-terminal-capacity-reduction-regulations
docker run --rm -v civic-data:/data civic show 2026-312
docker run --rm -v civic-data:/data -e CIVIC_USER_AGENT="civic/0.1 (+https://your-contact-url)" civic crawl --since 2026-01-01
```

Or with Compose: `docker compose run --rm civic crawl --since 2026-01-01`.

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
```

Everything goes in `./data` (override with `--data` or `CIVIC_DATA`):
`civic.db` (SQLite) and `raw/` (every fetched page, addressed by SHA-256).

`crawl` options: `--until`, `--no-testimony`, `--with-files` (downloads PDFs,
some are 70 MB), `--refresh`, `--limit N`. `show --show-private` displays
testimony names that are withheld by default.

## Scraping politely

- Every request sends `--user-agent` (default `civic/0.1 (+https://github.com/mpKness/civic)`;
  set `CIVIC_USER_AGENT` to include your own contact URL).
- At least `--interval` (default 2s, minimum 1s) plus jitter between requests to a host.
- robots.txt is checked before every request.
- Pages are cached for 24 hours and revalidated with conditional GETs; files are kept forever.
- Dropped connections and 429/5xx responses are retried twice with backoff.

A crawl of one week of Portland documents (about 40 documents with their
testimony pages) takes about 6 minutes on first run.

## Updating the Portland roster

Vote lists name councilors by surname. `internal/source/portland/roster.json`
maps those names to people for each period of service. When council
membership changes, add the new members (and an `end` date for departing
ones). Names that match no one are stored unresolved and listed after
`fetch`, `crawl` and `reparse`; civic never guesses.
