-- Only adopt connections linked by both ID and owner. Display names can be
-- changed or reused by personal keys. Look up each candidate by primary key.
ALTER TABLE api_keys ADD COLUMN IF NOT EXISTS qq_bot_managed BOOLEAN NOT NULL DEFAULT FALSE;

DO $$
DECLARE
    cfg JSONB;
    link RECORD;
    key_id BIGINT;
    owner_id BIGINT;
BEGIN
    BEGIN
        SELECT value::jsonb INTO cfg FROM settings WHERE key = 'qq_bot_config';
    EXCEPTION WHEN invalid_text_representation THEN
        RETURN;
    END;
    FOR link IN
        SELECT * FROM (VALUES
            (cfg->>'ai_connection', cfg->>'site_api_key_id', cfg->>'site_owner_id'),
            (cfg->>'image_ai_connection', cfg->>'image_site_api_key_id', cfg->>'image_site_owner_id')
        ) AS links(source, key_ref, owner_ref)
        WHERE source = 'site' AND key_ref ~ '^[1-9][0-9]{0,18}$' AND owner_ref ~ '^[1-9][0-9]{0,18}$'
    LOOP
        BEGIN
            key_id := link.key_ref::bigint;
            owner_id := link.owner_ref::bigint;
        EXCEPTION WHEN numeric_value_out_of_range THEN
            CONTINUE;
        END;
        UPDATE api_keys SET qq_bot_managed = TRUE
        WHERE id = key_id AND user_id = owner_id AND NOT qq_bot_managed;
    END LOOP;
END $$;
