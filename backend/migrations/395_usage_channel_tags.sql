SET LOCAL lock_timeout = '5s';

-- Request-time attribution, independent of routing channels, billing and the
-- current account binding. Nullable additions avoid rewriting existing logs.
ALTER TABLE usage_logs ADD COLUMN IF NOT EXISTS channel_tag_id BIGINT;
ALTER TABLE batch_image_jobs ADD COLUMN IF NOT EXISTS channel_tag_id BIGINT;

-- Reversible overlays target only unlabelled logs visible to the transaction
-- that confirmed the backfill. Late async settlements cannot join an old batch.
CREATE TABLE IF NOT EXISTS usage_channel_tag_backfills (
    id BIGSERIAL PRIMARY KEY,
    channel_tag_id BIGINT NOT NULL REFERENCES account_channel_tags(id),
    account_ids BIGINT[] NOT NULL CHECK (cardinality(account_ids) > 0),
    start_at TIMESTAMPTZ NOT NULL,
    end_at TIMESTAMPTZ NOT NULL CHECK (end_at > start_at),
    timezone TEXT NOT NULL,
    log_snapshot TXID_SNAPSHOT NOT NULL,
    requests BIGINT NOT NULL CHECK (requests > 0),
    created_by BIGINT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    revoked_by BIGINT,
    revoked_at TIMESTAMPTZ
);
