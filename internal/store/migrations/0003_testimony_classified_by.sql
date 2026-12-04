-- How a testimony submitter's kind was decided: "source" (the page said),
-- "rule" (privacy.Classifier rules) or "override" (manual correction file).
ALTER TABLE testimony ADD COLUMN classified_by TEXT NOT NULL DEFAULT '';
