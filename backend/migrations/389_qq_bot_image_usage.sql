-- Site image requests belong to the bot owner and have no API key.
SET LOCAL lock_timeout = '5s';
ALTER TABLE usage_logs
    DROP CONSTRAINT usage_logs_actor_check,
    ADD CONSTRAINT usage_logs_actor_check CHECK (
        (user_id IS NOT NULL AND api_key_id IS NOT NULL) OR
        (user_id IS NOT NULL AND user_id > 0 AND api_key_id IS NULL
            AND inbound_endpoint IS NOT DISTINCT FROM '/internal/qqbot/images') OR
        (user_id IS NULL AND api_key_id IS NULL AND (
            inbound_endpoint IS NOT DISTINCT FROM '/internal/channel-quality' OR
            inbound_endpoint IS NOT DISTINCT FROM '/internal/group-probe'
        ))
    ) NOT VALID;
