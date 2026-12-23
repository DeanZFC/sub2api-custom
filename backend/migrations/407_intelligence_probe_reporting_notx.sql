-- The report spans plans and groups, so put the time range first.
CREATE INDEX CONCURRENTLY IF NOT EXISTS intelligence_probe_report_period
    ON intelligence_probe_results (finished_at, model);
