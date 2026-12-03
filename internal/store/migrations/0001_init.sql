-- civic core schema. Jurisdiction-neutral: nothing here is Portland-specific.
-- Dates are TEXT 'YYYY-MM-DD'; timestamps are TEXT RFC 3339 in UTC.
-- Every fact table carries source_record_id (provenance).

CREATE TABLE jurisdiction (
    id   INTEGER PRIMARY KEY,
    slug TEXT NOT NULL UNIQUE,
    name TEXT NOT NULL,
    kind TEXT NOT NULL DEFAULT ''
);

CREATE TABLE body (
    id              INTEGER PRIMARY KEY,
    jurisdiction_id INTEGER NOT NULL REFERENCES jurisdiction(id),
    parent_id       INTEGER REFERENCES body(id),
    slug            TEXT NOT NULL,
    name            TEXT NOT NULL,
    kind            TEXT NOT NULL DEFAULT '',
    UNIQUE (jurisdiction_id, slug)
);

CREATE TABLE person (
    id           INTEGER PRIMARY KEY,
    display_name TEXT NOT NULL,
    sort_name    TEXT NOT NULL DEFAULT ''
);

CREATE TABLE person_alias (
    person_id  INTEGER NOT NULL REFERENCES person(id),
    body_id    INTEGER NOT NULL REFERENCES body(id),
    alias      TEXT NOT NULL,
    valid_from TEXT NOT NULL DEFAULT '',
    valid_to   TEXT NOT NULL DEFAULT '',
    UNIQUE (body_id, alias, person_id, valid_from)
);

CREATE TABLE membership (
    person_id INTEGER NOT NULL REFERENCES person(id),
    body_id   INTEGER NOT NULL REFERENCES body(id),
    role      TEXT NOT NULL DEFAULT '',
    district  TEXT NOT NULL DEFAULT '',
    start     TEXT NOT NULL DEFAULT '',
    "end"     TEXT NOT NULL DEFAULT '',
    UNIQUE (person_id, body_id, role, start)
);

CREATE TABLE source_record (
    id            INTEGER PRIMARY KEY,
    url           TEXT NOT NULL,
    final_url     TEXT NOT NULL DEFAULT '',
    fetched_at    TEXT NOT NULL,
    http_status   INTEGER NOT NULL,
    content_type  TEXT NOT NULL DEFAULT '',
    sha256        TEXT NOT NULL,
    size          INTEGER NOT NULL,
    etag          TEXT NOT NULL DEFAULT '',
    last_modified TEXT NOT NULL DEFAULT '',
    adapter_id    TEXT NOT NULL DEFAULT '',
    page_kind     TEXT NOT NULL DEFAULT ''
);
CREATE INDEX source_record_url ON source_record(url, fetched_at);
CREATE INDEX source_record_final_url ON source_record(final_url, fetched_at);

CREATE TABLE parse_run (
    id               INTEGER PRIMARY KEY,
    source_record_id INTEGER NOT NULL REFERENCES source_record(id),
    adapter_id       TEXT NOT NULL,
    parser_version   TEXT NOT NULL,
    ran_at           TEXT NOT NULL,
    error            TEXT NOT NULL DEFAULT ''
);

CREATE TABLE meeting (
    id               INTEGER PRIMARY KEY,
    body_id          INTEGER NOT NULL REFERENCES body(id),
    date             TEXT NOT NULL,
    starts_at        TEXT NOT NULL DEFAULT '',
    kind             TEXT NOT NULL DEFAULT '',
    agenda_url       TEXT NOT NULL DEFAULT '',
    external_id      TEXT NOT NULL DEFAULT '',
    source_record_id INTEGER REFERENCES source_record(id),
    UNIQUE (body_id, date, external_id)
);

CREATE TABLE document (
    id                      INTEGER PRIMARY KEY,
    jurisdiction_id         INTEGER NOT NULL REFERENCES jurisdiction(id),
    adapter_id              TEXT NOT NULL,
    external_id             TEXT NOT NULL,
    doc_type                TEXT NOT NULL DEFAULT '',
    title                   TEXT NOT NULL DEFAULT '',
    short_title             TEXT NOT NULL DEFAULT '',
    status                  TEXT NOT NULL DEFAULT '',
    status_raw              TEXT NOT NULL DEFAULT '',
    amended_by_body         INTEGER NOT NULL DEFAULT 0,
    introduced_by_text      TEXT NOT NULL DEFAULT '',
    introduced_by_person_id INTEGER REFERENCES person(id),
    department              TEXT NOT NULL DEFAULT '',
    final_action_date       TEXT NOT NULL DEFAULT '',
    effective_date          TEXT NOT NULL DEFAULT '',
    canonical_url           TEXT NOT NULL DEFAULT '',
    source_record_id        INTEGER NOT NULL REFERENCES source_record(id),
    UNIQUE (adapter_id, external_id)
);

CREATE TABLE document_identifier (
    document_id INTEGER NOT NULL REFERENCES document(id) ON DELETE CASCADE,
    scheme      TEXT NOT NULL,
    value       TEXT NOT NULL,
    UNIQUE (document_id, scheme, value)
);
CREATE INDEX document_identifier_value ON document_identifier(value);

CREATE TABLE document_event (
    id               INTEGER PRIMARY KEY,
    document_id      INTEGER NOT NULL REFERENCES document(id) ON DELETE CASCADE,
    meeting_id       INTEGER REFERENCES meeting(id),
    body_id          INTEGER REFERENCES body(id),
    occurred_on      TEXT NOT NULL DEFAULT '',
    seq              INTEGER NOT NULL,
    agenda_item_ref  TEXT NOT NULL DEFAULT '',
    agenda_kind      TEXT NOT NULL DEFAULT '',
    action           TEXT NOT NULL DEFAULT '',
    amended_action   INTEGER NOT NULL DEFAULT 0,
    action_raw       TEXT NOT NULL DEFAULT '',
    notes_raw        TEXT NOT NULL DEFAULT '',
    source_record_id INTEGER NOT NULL REFERENCES source_record(id)
);
CREATE INDEX document_event_doc ON document_event(document_id, seq);
CREATE INDEX document_event_meeting ON document_event(meeting_id);

CREATE TABLE amendment (
    id               INTEGER PRIMARY KEY,
    document_id      INTEGER NOT NULL REFERENCES document(id) ON DELETE CASCADE,
    label            TEXT NOT NULL,
    status           TEXT NOT NULL DEFAULT '',
    status_raw       TEXT NOT NULL DEFAULT '',
    offered_on       TEXT NOT NULL DEFAULT '',
    file_url         TEXT NOT NULL DEFAULT '',
    title_raw        TEXT NOT NULL DEFAULT '',
    source_record_id INTEGER NOT NULL REFERENCES source_record(id)
);

CREATE TABLE motion (
    id                 INTEGER PRIMARY KEY,
    event_id           INTEGER NOT NULL REFERENCES document_event(id) ON DELETE CASCADE,
    seq                INTEGER NOT NULL,
    kind               TEXT NOT NULL DEFAULT '',
    text_raw           TEXT NOT NULL DEFAULT '',
    amendment_label    TEXT NOT NULL DEFAULT '',
    amendment_id       INTEGER REFERENCES amendment(id) ON DELETE SET NULL,
    mover_name_raw     TEXT NOT NULL DEFAULT '',
    mover_person_id    INTEGER REFERENCES person(id),
    seconder_name_raw  TEXT NOT NULL DEFAULT '',
    seconder_person_id INTEGER REFERENCES person(id),
    result             TEXT NOT NULL DEFAULT '',
    source_record_id   INTEGER NOT NULL REFERENCES source_record(id)
);

CREATE TABLE roll_call (
    id               INTEGER PRIMARY KEY,
    event_id         INTEGER NOT NULL REFERENCES document_event(id) ON DELETE CASCADE,
    motion_id        INTEGER REFERENCES motion(id) ON DELETE CASCADE,
    seq              INTEGER NOT NULL,
    question_raw     TEXT NOT NULL DEFAULT '',
    result           TEXT NOT NULL DEFAULT '',
    source_record_id INTEGER NOT NULL REFERENCES source_record(id)
);

CREATE TABLE vote (
    roll_call_id     INTEGER NOT NULL REFERENCES roll_call(id) ON DELETE CASCADE,
    person_id        INTEGER REFERENCES person(id),
    name_raw         TEXT NOT NULL,
    value            TEXT NOT NULL,
    value_raw        TEXT NOT NULL DEFAULT '',
    source_record_id INTEGER NOT NULL REFERENCES source_record(id)
);
CREATE INDEX vote_person ON vote(person_id);

CREATE TABLE document_file (
    id                INTEGER PRIMARY KEY,
    document_id       INTEGER NOT NULL REFERENCES document(id) ON DELETE CASCADE,
    kind              TEXT NOT NULL DEFAULT '',
    label             TEXT NOT NULL DEFAULT '',
    url               TEXT NOT NULL,
    size_text         TEXT NOT NULL DEFAULT '',
    fetched_record_id INTEGER REFERENCES source_record(id),
    source_record_id  INTEGER NOT NULL REFERENCES source_record(id)
);

CREATE TABLE testimony (
    id               INTEGER PRIMARY KEY,
    document_id      INTEGER NOT NULL REFERENCES document(id) ON DELETE CASCADE,
    event_id         INTEGER REFERENCES document_event(id) ON DELETE SET NULL,
    submitter_name   TEXT NOT NULL DEFAULT '',
    organization     TEXT NOT NULL DEFAULT '',
    submitter_kind   TEXT NOT NULL DEFAULT '',
    position         TEXT NOT NULL DEFAULT '',
    position_raw     TEXT NOT NULL DEFAULT '',
    comment          TEXT NOT NULL DEFAULT '',
    submitted_at     TEXT NOT NULL DEFAULT '',
    channel          TEXT NOT NULL DEFAULT '',
    external_id      TEXT NOT NULL DEFAULT '',
    source_record_id INTEGER NOT NULL REFERENCES source_record(id)
);
CREATE INDEX testimony_doc ON testimony(document_id);

CREATE TABLE issue (
    id      INTEGER PRIMARY KEY,
    slug    TEXT NOT NULL UNIQUE,
    title   TEXT NOT NULL,
    summary TEXT NOT NULL DEFAULT ''
);

CREATE TABLE issue_document (
    issue_id      INTEGER NOT NULL REFERENCES issue(id) ON DELETE CASCADE,
    document_id   INTEGER NOT NULL REFERENCES document(id) ON DELETE CASCADE,
    relation_note TEXT NOT NULL DEFAULT '',
    UNIQUE (issue_id, document_id)
);
