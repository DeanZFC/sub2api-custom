-- Independent supplier labels. Only a parent account owns a binding.
CREATE TABLE IF NOT EXISTS account_channel_tags (
    id BIGSERIAL PRIMARY KEY,
    name VARCHAR(64) NOT NULL CHECK (name = btrim(name) AND name <> ''),
    color VARCHAR(7) NOT NULL CHECK (color ~ '^#[A-Fa-f0-9]{6}$'),
    archived BOOLEAN NOT NULL DEFAULT FALSE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE UNIQUE INDEX IF NOT EXISTS account_channel_tags_name_key ON account_channel_tags (lower(name));

ALTER TABLE accounts ADD COLUMN IF NOT EXISTS channel_tag_id BIGINT REFERENCES account_channel_tags(id);
CREATE INDEX IF NOT EXISTS accounts_channel_tag_live_idx ON accounts (channel_tag_id)
    WHERE deleted_at IS NULL AND channel_tag_id IS NOT NULL;
