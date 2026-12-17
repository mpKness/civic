-- Places named in a document's page text (addresses, streets, neighborhoods,
-- named areas, council districts). Rewritten on every parse, like references.
CREATE TABLE document_place (
    id               INTEGER PRIMARY KEY,
    document_id      INTEGER NOT NULL REFERENCES document(id) ON DELETE CASCADE,
    kind             TEXT NOT NULL,  -- address, taxlot, street, neighborhood, area, district, citywide
    value            TEXT NOT NULL,  -- normalized
    text             TEXT NOT NULL DEFAULT '',
    context          TEXT NOT NULL DEFAULT '',
    in_title         INTEGER NOT NULL DEFAULT 0,
    source_record_id INTEGER NOT NULL REFERENCES source_record(id),
    UNIQUE (document_id, kind, value)
);
CREATE INDEX document_place_value ON document_place(kind, value);

-- Address lookups, kept so each address is looked up once. Lookups that
-- failed for network reasons are not kept.
CREATE TABLE geocode (
    query      TEXT PRIMARY KEY,
    status     TEXT NOT NULL,  -- matched, nomatch
    lon        REAL NOT NULL DEFAULT 0,
    lat        REAL NOT NULL DEFAULT 0,
    matched    TEXT NOT NULL DEFAULT '',  -- the address as the geocoder matched it
    source     TEXT NOT NULL,             -- e.g. census
    fetched_at TEXT NOT NULL
);

-- Areas of the city a document is about: suggested from its places, decided
-- by a person. Rejected rows are kept so they are never suggested again.
-- layer is a boundary layer id (council_district, neighborhood) or area
-- (a named part of the city) or citywide.
CREATE TABLE document_area (
    id          INTEGER PRIMARY KEY,
    document_id INTEGER NOT NULL REFERENCES document(id) ON DELETE CASCADE,
    layer       TEXT NOT NULL,
    name        TEXT NOT NULL,
    status      TEXT NOT NULL,  -- suggested, approved, rejected
    origin      TEXT NOT NULL,  -- address, neighborhood, district, area, citywide, manual
    evidence    TEXT NOT NULL DEFAULT '',
    score       REAL NOT NULL DEFAULT 0,
    created_at  TEXT NOT NULL,
    decided_at  TEXT NOT NULL DEFAULT '',
    decided_by  TEXT NOT NULL DEFAULT '',
    UNIQUE (document_id, layer, name)
);
CREATE INDEX document_area_status ON document_area(status);
CREATE INDEX document_area_area ON document_area(layer, name);
