-- The normal (request_id, api_key_id) index allows multiple NULL keys.
CREATE UNIQUE INDEX CONCURRENTLY IF NOT EXISTS idx_usage_logs_keyless_user_request
    ON usage_logs (user_id, request_id)
    WHERE api_key_id IS NULL AND user_id IS NOT NULL;
