-- Full-text search over documents. One row per document (rowid = document
-- id): its title, other names (short title, numbers, bureau, sponsor), its
-- "what it does" summary and the page's text. Porter stemming lets
-- "parks" find "park" and "parking". Filled by SaveDocument; the page text
-- arrives with `civic reparse`, titles are copied in now.
CREATE VIRTUAL TABLE document_fts USING fts5(
    title, names, summary, body,
    tokenize = 'porter unicode61 remove_diacritics 2'
);
INSERT INTO document_fts(rowid, title, names, summary, body)
SELECT d.id, d.title,
       trim(d.short_title || ' ' || d.external_id || ' ' ||
            COALESCE((SELECT group_concat(value, ' ') FROM document_identifier i WHERE i.document_id = d.id), '') || ' ' ||
            d.department || ' ' || d.introduced_by_text),
       d.summary, ''
FROM document d;
