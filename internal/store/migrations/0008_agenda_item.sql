-- Agendas: each meeting's items in the order the agenda lists them. Items
-- name their document by number and URL, so an upcoming item can be shown
-- before its document page is fetched.
ALTER TABLE meeting ADD COLUMN status TEXT NOT NULL DEFAULT '';  -- the source's session status, e.g. Adjourned

CREATE TABLE agenda_item (
    id               INTEGER PRIMARY KEY,
    meeting_id       INTEGER NOT NULL REFERENCES meeting(id),
    agenda_url       TEXT NOT NULL,
    external_id      TEXT NOT NULL DEFAULT '',
    seq              INTEGER NOT NULL,
    number           TEXT NOT NULL DEFAULT '',
    section          TEXT NOT NULL DEFAULT '',
    document_url     TEXT NOT NULL DEFAULT '',
    document_number  TEXT NOT NULL DEFAULT '',
    title            TEXT NOT NULL DEFAULT '',
    doc_type         TEXT NOT NULL DEFAULT '',
    time_requested   TEXT NOT NULL DEFAULT '',
    note             TEXT NOT NULL DEFAULT '',
    disposition      TEXT NOT NULL DEFAULT '',
    source_record_id INTEGER NOT NULL REFERENCES source_record(id)
);
CREATE INDEX agenda_item_meeting ON agenda_item(meeting_id, seq);
CREATE INDEX agenda_item_url ON agenda_item(agenda_url);
CREATE INDEX agenda_item_document ON agenda_item(document_number);
CREATE INDEX document_canonical_url ON document(canonical_url);
ALTER TABLE crawl_run ADD COLUMN agendas INTEGER NOT NULL DEFAULT 0;
