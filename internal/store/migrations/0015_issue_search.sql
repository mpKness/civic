-- Searches an Issue keeps watching. After each crawl, documents added since
-- the search was saved (id > after_id) that match it are suggested for the
-- Issue. An Issue can have several. Only what says "about this subject" is
-- kept (words, topic, type, area, council), not status or dates.
CREATE TABLE issue_search (
    id              INTEGER PRIMARY KEY,
    issue_id        INTEGER NOT NULL REFERENCES issue(id) ON DELETE CASCADE,
    q               TEXT NOT NULL,
    topic           TEXT NOT NULL DEFAULT '',
    doc_type        TEXT NOT NULL DEFAULT '',
    area_layer      TEXT NOT NULL DEFAULT '',
    area_name       TEXT NOT NULL DEFAULT '',
    jurisdiction_id INTEGER NOT NULL DEFAULT 0,  -- 0: every council
    after_id        INTEGER NOT NULL DEFAULT 0,
    created_at      TEXT NOT NULL DEFAULT '',
    UNIQUE (issue_id, q, topic, doc_type, area_layer, area_name, jurisdiction_id)
);
-- The search a suggested document came from; 0 when links suggested it.
ALTER TABLE issue_document ADD COLUMN search_id INTEGER NOT NULL DEFAULT 0;
