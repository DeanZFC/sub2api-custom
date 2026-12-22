SET LOCAL lock_timeout = '5s';

-- Gateway request time includes work before forwarding. Historical rows
-- cannot be reconstructed from duration_ms and must stay NULL.
ALTER TABLE usage_logs ADD COLUMN IF NOT EXISTS request_duration_ms INTEGER;
