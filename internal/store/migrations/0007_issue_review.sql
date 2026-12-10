-- Issues can be suggested by the system and approved or rejected by a
-- person, like links. Existing issues were curated, so they are approved.
ALTER TABLE issue ADD COLUMN status TEXT NOT NULL DEFAULT 'approved';  -- suggested, approved, rejected
ALTER TABLE issue ADD COLUMN origin TEXT NOT NULL DEFAULT 'manual';    -- suggested, manual
ALTER TABLE issue ADD COLUMN evidence TEXT NOT NULL DEFAULT '';
-- For suggested and rejected issues: the sorted member document ids, so the
-- same group is not suggested again after a rejection.
ALTER TABLE issue ADD COLUMN signature TEXT NOT NULL DEFAULT '';
ALTER TABLE issue ADD COLUMN created_at TEXT NOT NULL DEFAULT '';
ALTER TABLE issue ADD COLUMN decided_at TEXT NOT NULL DEFAULT '';
-- A document can be suggested for an approved issue, and a suggestion can
-- be rejected so it is not made again.
ALTER TABLE issue_document ADD COLUMN status TEXT NOT NULL DEFAULT 'approved';
ALTER TABLE issue_document ADD COLUMN evidence TEXT NOT NULL DEFAULT '';
CREATE INDEX issue_status ON issue(status);
CREATE INDEX issue_document_doc ON issue_document(document_id);
