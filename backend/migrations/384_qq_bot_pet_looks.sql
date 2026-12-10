-- The original portrait and legacy outfit remain available for restoring the pet.
ALTER TABLE qq_bot_group_pets
    ADD COLUMN IF NOT EXISTS outfit_portrait BYTEA,
    ADD COLUMN IF NOT EXISTS outfit_label TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS look_version BIGINT NOT NULL DEFAULT 0;
