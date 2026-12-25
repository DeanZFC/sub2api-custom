-- Skip unrelated usage and history predating upstream cache snapshots.
CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_usage_logs_cache_control_created_at
    ON usage_logs (created_at)
    WHERE upstream_cache_read_tokens IS NOT NULL;
