SET LOCAL lock_timeout = '5s';

-- Store only the original cache count on reclassified requests. An explicit
-- zero is significant. Earlier rows have no recoverable upstream split.
ALTER TABLE usage_logs ADD COLUMN IF NOT EXISTS upstream_cache_read_tokens INTEGER;
