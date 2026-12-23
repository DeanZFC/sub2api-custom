-- Only new, comparable suites need an index. Keep existing probe history intact.
CREATE INDEX CONCURRENTLY IF NOT EXISTS intelligence_probe_comparison_accounts
    ON intelligence_probe_results (plan_id, (detail #>> '{comparison,id}'), account_id, finished_at DESC, id DESC)
    WHERE kind = 'capability' AND detail ? 'comparison';
