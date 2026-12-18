SET LOCAL lock_timeout = '5s';

-- Preserve the billed cost breakdown before the user multiplier. Historical
-- rows have no such snapshot and retain their original costs.
ALTER TABLE usage_logs ADD COLUMN IF NOT EXISTS service_tier_waiver JSONB;
