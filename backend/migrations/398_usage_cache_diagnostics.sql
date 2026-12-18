SET LOCAL lock_timeout = '5s';

-- Optional, per-request cache fingerprints and reporting flags. Historical
-- rows stay NULL and expire alongside the corresponding usage records.
ALTER TABLE usage_logs ADD COLUMN IF NOT EXISTS cache_diagnostics JSONB;
