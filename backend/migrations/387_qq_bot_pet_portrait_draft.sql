-- Keep the last generated replacement separate from the live group portrait.
ALTER TABLE qq_bot_group_pets
    ADD COLUMN IF NOT EXISTS portrait_draft_id TEXT,
    ADD COLUMN IF NOT EXISTS portrait_draft BYTEA,
    ADD COLUMN IF NOT EXISTS portrait_draft_appearance TEXT;
