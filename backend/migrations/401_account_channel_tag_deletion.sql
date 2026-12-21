SET LOCAL lock_timeout = '5s';

-- Keep the original ID and display name for request-time usage and backfills.
ALTER TABLE account_channel_tags ADD COLUMN IF NOT EXISTS deleted_at TIMESTAMPTZ;

CREATE UNIQUE INDEX IF NOT EXISTS account_channel_tags_live_name_key
    ON account_channel_tags (lower(name)) WHERE deleted_at IS NULL;
DROP INDEX IF EXISTS account_channel_tags_name_key;
