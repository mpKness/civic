-- Typed links between documents. The system suggests them (from references
-- and from similarity); a person approves, retypes or rejects them. A
-- rejected suggestion is kept so it is never suggested again.
CREATE TABLE document_link (
    id               INTEGER PRIMARY KEY,
    from_document_id INTEGER NOT NULL REFERENCES document(id) ON DELETE CASCADE,
    to_document_id   INTEGER REFERENCES document(id) ON DELETE CASCADE,
    -- The target's number when it is listed in the catalog but not stored.
    to_value         TEXT NOT NULL DEFAULT '',
    -- "doc:<id>" or "num:<value>": one row per pair, whatever its status.
    target_key       TEXT NOT NULL,
    kind             TEXT NOT NULL,  -- cites, amends, replaces, repeals, related, companion
    status           TEXT NOT NULL,  -- suggested, approved, rejected
    origin           TEXT NOT NULL,  -- reference, similar, manual
    evidence         TEXT NOT NULL DEFAULT '',
    score            REAL NOT NULL DEFAULT 0,
    created_at       TEXT NOT NULL,
    decided_at       TEXT NOT NULL DEFAULT '',
    decided_by       TEXT NOT NULL DEFAULT '',
    UNIQUE (from_document_id, target_key)
);
CREATE INDEX document_link_to ON document_link(to_document_id);
CREATE INDEX document_link_status ON document_link(status);
