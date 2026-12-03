-- Group probes use system-owned usage records, like scheduled quality tests.
-- Keep customer actor pairs mandatory for every other inbound endpoint.
SET LOCAL lock_timeout = '5s';
ALTER TABLE usage_logs
    DROP CONSTRAINT usage_logs_actor_check,
    ADD CONSTRAINT usage_logs_actor_check CHECK (
        (user_id IS NOT NULL AND api_key_id IS NOT NULL) OR
        (user_id IS NULL AND api_key_id IS NULL AND (
            inbound_endpoint IS NOT DISTINCT FROM '/internal/channel-quality' OR
            inbound_endpoint IS NOT DISTINCT FROM '/internal/group-probe'
        ))
    ) NOT VALID;
