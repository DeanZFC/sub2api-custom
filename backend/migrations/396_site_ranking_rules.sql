-- Only promote rules from the bot currently configured on this installation.
-- Other bots may have obsolete prize schedules. Keep all historical rows intact.
INSERT INTO settings (key, value, updated_at)
SELECT 'site_ranking_config', value, updated_at
FROM settings
WHERE key = 'qq_bot_ranking_config:' || (
    SELECT value::jsonb->>'app_id' FROM settings WHERE key = 'qq_bot_config'
)
ON CONFLICT (key) DO NOTHING;

-- An empty app_id represents the site schedule. Settlements and awards retain
-- their original bot metadata and are checked across all app IDs.
INSERT INTO qq_bot_ranking_config_versions (app_id, effective_day, config, updated_at)
SELECT '', effective_day, config, updated_at
FROM qq_bot_ranking_config_versions
WHERE app_id = (
    SELECT value::jsonb->>'app_id' FROM settings WHERE key = 'qq_bot_config'
)
ON CONFLICT (app_id, effective_day) DO NOTHING;

CREATE INDEX IF NOT EXISTS idx_qq_bot_ranking_claims_site_user
    ON qq_bot_ranking_claims (user_id, ranking_day DESC, id DESC);
