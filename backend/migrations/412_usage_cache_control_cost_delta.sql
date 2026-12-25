SET LOCAL lock_timeout = '5s';

-- Signed difference in customer billing, with each quote rounded at settlement
-- precision. NULL preserves the distinction between legacy and zero-impact rows.
ALTER TABLE usage_logs ADD COLUMN IF NOT EXISTS cache_control_cost_delta NUMERIC(20, 8);
