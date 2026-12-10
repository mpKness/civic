-- Documents as the source's listings show them, whether or not their pages
-- have been fetched. One row per document: keyed by the source's document
-- number when the listing shows one (a document's URL changes when it
-- passes), else by URL.
CREATE TABLE document_catalog (
    id               INTEGER PRIMARY KEY,
    adapter_id       TEXT NOT NULL,
    key              TEXT NOT NULL,
    url              TEXT NOT NULL,
    external_id      TEXT NOT NULL DEFAULT '',
    number           TEXT NOT NULL DEFAULT '',
    doc_type         TEXT NOT NULL DEFAULT '',
    title            TEXT NOT NULL DEFAULT '',
    disposition      TEXT NOT NULL DEFAULT '',
    listed_date      TEXT NOT NULL DEFAULT '',
    source_record_id INTEGER NOT NULL REFERENCES source_record(id),
    seen_at          TEXT NOT NULL,
    UNIQUE (adapter_id, key)
);
CREATE INDEX document_catalog_external ON document_catalog(external_id);
CREATE INDEX document_catalog_number ON document_catalog(number);
