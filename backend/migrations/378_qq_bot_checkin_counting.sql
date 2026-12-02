-- Persist qualification at successful check-in. Existing attendance remains valid;
-- later configuration or usage changes must not rewrite historical progress.
ALTER TABLE qq_bot_rewards ADD COLUMN IF NOT EXISTS checkin_counted BOOLEAN NOT NULL DEFAULT TRUE;
