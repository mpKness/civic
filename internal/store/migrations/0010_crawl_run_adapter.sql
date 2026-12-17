-- Which adapter a crawl ran: '' means every adapter. Crawls recorded before
-- civic had more than one adapter were all Portland's.
ALTER TABLE crawl_run ADD COLUMN adapter TEXT NOT NULL DEFAULT '';
UPDATE crawl_run SET adapter = 'portland-council';
