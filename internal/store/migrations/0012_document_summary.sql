-- A short "what it does" line, from the source's own purpose statement
-- (Portland's impact statement). Filled by `civic reparse`.
ALTER TABLE document ADD COLUMN summary TEXT NOT NULL DEFAULT '';
