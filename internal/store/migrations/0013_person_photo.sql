-- Official headshots. The roster names each person's profile page on the
-- source site; `civic photos` (and each crawl) fetches the headshot shown
-- there into data. The credit and page are shown with the photo.
CREATE TABLE person_photo (
    person_id    INTEGER PRIMARY KEY REFERENCES person(id) ON DELETE CASCADE,
    page_url     TEXT NOT NULL,
    credit       TEXT NOT NULL DEFAULT '',
    image_url    TEXT NOT NULL DEFAULT '',
    content_type TEXT NOT NULL DEFAULT '',
    data         BLOB,
    fetched_at   TEXT NOT NULL DEFAULT ''
);
