-- One row per crawl, whether started from the CLI or the web UI.
CREATE TABLE crawl_run (
    id              INTEGER PRIMARY KEY,
    trigger         TEXT NOT NULL DEFAULT '',  -- cli, web
    status          TEXT NOT NULL,             -- running, succeeded, failed, cancelled, interrupted
    started_at      TEXT NOT NULL,
    finished_at     TEXT NOT NULL DEFAULT '',
    since           TEXT NOT NULL,
    until           TEXT NOT NULL DEFAULT '',
    doc_limit       INTEGER NOT NULL DEFAULT 0,
    testimony       INTEGER NOT NULL DEFAULT 0,
    files           INTEGER NOT NULL DEFAULT 0,
    refresh         INTEGER NOT NULL DEFAULT 0,
    index_pages     INTEGER NOT NULL DEFAULT 0,
    documents       INTEGER NOT NULL DEFAULT 0,
    testimony_items INTEGER NOT NULL DEFAULT 0,
    files_fetched   INTEGER NOT NULL DEFAULT 0,
    from_cache      INTEGER NOT NULL DEFAULT 0,
    errors_json     TEXT NOT NULL DEFAULT '[]',
    unresolved_json TEXT NOT NULL DEFAULT '{}',
    error           TEXT NOT NULL DEFAULT ''
);
CREATE INDEX crawl_run_started ON crawl_run(started_at);
