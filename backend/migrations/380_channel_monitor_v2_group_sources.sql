ALTER TABLE channel_monitor_v2_config
    ADD COLUMN IF NOT EXISTS group_sources JSONB NOT NULL DEFAULT '{}'::jsonb
    CHECK (jsonb_typeof(group_sources) = 'object');
