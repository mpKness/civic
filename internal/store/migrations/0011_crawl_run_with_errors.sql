-- Runs that hit page errors used to be recorded as "succeeded". Mark them
-- "with_errors", or "failed" when no page loaded at all.
UPDATE crawl_run SET status = 'failed',
	error = CASE WHEN json_array_length(errors_json) = 1 THEN 'the only page requested failed'
		ELSE 'all ' || json_array_length(errors_json) || ' pages requested failed' END
	WHERE status = 'succeeded' AND json_array_length(errors_json) > 0
		AND index_pages = 0 AND documents = 0 AND agendas = 0 AND from_cache = 0;
UPDATE crawl_run SET status = 'with_errors' WHERE status = 'succeeded' AND json_array_length(errors_json) > 0;
