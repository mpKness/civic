-- Mentions of other records found in a document's text and links. Targets
-- are matched at query time against document identifiers and the catalog.
CREATE TABLE document_reference (
    id               INTEGER PRIMARY KEY,
    document_id      INTEGER NOT NULL REFERENCES document(id) ON DELETE CASCADE,
    kind             TEXT NOT NULL,
    value            TEXT NOT NULL,
    context          TEXT NOT NULL DEFAULT '',
    source_record_id INTEGER NOT NULL REFERENCES source_record(id),
    UNIQUE (document_id, kind, value)
);
CREATE INDEX document_reference_value ON document_reference(value);
