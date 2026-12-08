-- Preserve lifetime consumed amounts and cycle numbers when a rule changes.
ALTER TABLE qq_bot_periodic_growth_progress
    ADD COLUMN IF NOT EXISTS window_started_at TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS window_consumed NUMERIC NOT NULL DEFAULT 0 CHECK (window_consumed >= 0);

-- Set a common lower bound for existing growth tasks and check-in milestones.
-- Only existing settings need upgrading. New configurations stamp each rule
-- at save time. Reapplying this migration must not advance the boundary.
UPDATE settings
SET value = (value::jsonb || jsonb_build_object('growth_history_cutoff', statement_timestamp()))::text,
    updated_at = statement_timestamp()
WHERE key = 'qq_bot_checkin_config'
  AND NOT (value::jsonb ? 'growth_history_cutoff');
