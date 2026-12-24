SET LOCAL lock_timeout = '5s';

-- The main counters record upstream usage. Only customer requests with
-- cache telemetry can be reclassified, so one signed delta (billed minus
-- upstream reads) also recovers the eligible input and read counters.
-- Preserve existing coverage and history even after source logs expire.
ALTER TABLE channel_monitor_v2_metrics_1m
    ADD COLUMN IF NOT EXISTS billed_cache_read_delta BIGINT NOT NULL DEFAULT 0;
ALTER TABLE channel_monitor_v2_user_metrics_1m
    ADD COLUMN IF NOT EXISTS billed_cache_read_delta BIGINT NOT NULL DEFAULT 0;
ALTER TABLE channel_monitor_v2_metrics_rollup
    ADD COLUMN IF NOT EXISTS billed_cache_read_delta BIGINT NOT NULL DEFAULT 0;
ALTER TABLE channel_monitor_v2_user_metrics_rollup
    ADD COLUMN IF NOT EXISTS billed_cache_read_delta BIGINT NOT NULL DEFAULT 0;
