-- Only confirmed, enumerated preferences. No raw requests or model output.
CREATE TABLE IF NOT EXISTS qq_bot_assistant_preferences (
    app_id TEXT NOT NULL,
    sandbox BOOLEAN NOT NULL,
    group_id TEXT NOT NULL,
    member_id TEXT NOT NULL,
    category TEXT NOT NULL CHECK (category IN ('platform','editor','language','style','code')),
    preference TEXT NOT NULL CHECK (char_length(preference) BETWEEN 1 AND 40),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (app_id, sandbox, group_id, member_id, category)
);
CREATE INDEX IF NOT EXISTS idx_qq_bot_assistant_preferences_updated
    ON qq_bot_assistant_preferences(updated_at);
