-- New draws consume only persisted activity chance grants. Preserve immutable
-- draw results/snapshots and the lifetime draw count used for guarantees.
DO $$
DECLARE
    draw RECORD;
    previous_user BIGINT;
    recharge_used NUMERIC := 0;
    recharge_quota NUMERIC;
    step NUMERIC;
    chances NUMERIC;
BEGIN
    -- The column is also the one-time backfill marker. A repeat must never
    -- reclassify draws made after the feature was retired.
    IF NOT EXISTS (
        SELECT 1 FROM pg_attribute
        WHERE attrelid = 'qq_bot_lottery_draws'::regclass
          AND attname = 'bonus_chances_used' AND NOT attisdropped
    ) THEN
        ALTER TABLE qq_bot_lottery_draws ADD COLUMN bonus_chances_used SMALLINT;

        -- The old pool did not record each draw's funding source. Attribute
        -- recharge chances first as a historical compatibility convention,
        -- using each draw's own snapshot, never today's settings or payments.
        -- Stream once in account/draw order, holding only one account counter.
        FOR draw IN SELECT id, user_id, config_snapshot, recharge_total
                    FROM qq_bot_lottery_draws ORDER BY user_id, id LOOP
            IF previous_user IS DISTINCT FROM draw.user_id THEN
                previous_user := draw.user_id;
                recharge_used := 0;
            END IF;
            recharge_quota := 0;
            -- Missing fields were omitted for disabled rules. Do not invent
            -- a default rule: that would refund ordinary grants already spent.
            IF jsonb_typeof(draw.config_snapshot -> 'recharge_step') = 'number'
               AND jsonb_typeof(draw.config_snapshot -> 'chances_per_step') = 'number' THEN
                step := (draw.config_snapshot ->> 'recharge_step')::numeric;
                chances := (draw.config_snapshot ->> 'chances_per_step')::numeric;
                IF step > 0 AND chances > 0 AND chances = trunc(chances) THEN
                    recharge_quota := floor(draw.recharge_total / step) * chances;
                END IF;
            END IF;
            IF recharge_quota > recharge_used THEN
                UPDATE qq_bot_lottery_draws SET bonus_chances_used = 0 WHERE id = draw.id;
                recharge_used := recharge_used + 1;
            ELSE
                UPDATE qq_bot_lottery_draws SET bonus_chances_used = 1 WHERE id = draw.id;
            END IF;
        END LOOP;
        ALTER TABLE qq_bot_lottery_draws
            ALTER COLUMN bonus_chances_used SET DEFAULT 1,
            ALTER COLUMN bonus_chances_used SET NOT NULL,
            ADD CONSTRAINT qq_bot_lottery_draws_bonus_chances_used_check CHECK (bonus_chances_used IN (0, 1));
    END IF;
END $$;

COMMENT ON COLUMN qq_bot_lottery_draws.bonus_chances_used IS
    'Ordinary activity chances consumed: 1 for new draws; historical draws use recharge-first attribution';

-- Remove retired configuration without touching similarly named ordinary tasks.
UPDATE settings
SET value = (value::jsonb - 'recharge_step' - 'chances_per_step' - 'recharge_rule_version')::text,
    updated_at = NOW()
WHERE key = 'qq_bot_lottery_config'
  AND value::jsonb ?| ARRAY['recharge_step', 'chances_per_step', 'recharge_rule_version'];

WITH configs AS (
    SELECT key, value::jsonb AS config, value::jsonb -> 'growth' AS growth
    FROM settings
    WHERE key = 'qq_bot_checkin_config' AND jsonb_typeof(value::jsonb -> 'growth') = 'object'
), stripped AS (
    SELECT key, config, (growth - 'lottery_recharge') ||
        CASE WHEN jsonb_typeof(growth -> 'tasks') = 'array' THEN
            jsonb_build_object('tasks', COALESCE((
                SELECT jsonb_agg(task ORDER BY ordinal)
                FROM jsonb_array_elements(growth -> 'tasks') WITH ORDINALITY AS t(task, ordinal)
                WHERE task -> 'live_lottery_recharge' IS DISTINCT FROM 'true'::jsonb
            ), '[]'::jsonb)) ELSE '{}'::jsonb END ||
        CASE WHEN jsonb_typeof(growth -> 'periodic_tasks') = 'array' THEN
            jsonb_build_object('periodic_tasks', COALESCE((
                SELECT jsonb_agg(task ORDER BY ordinal)
                FROM jsonb_array_elements(growth -> 'periodic_tasks') WITH ORDINALITY AS t(task, ordinal)
                WHERE task -> 'live_lottery_recharge' IS DISTINCT FROM 'true'::jsonb
            ), '[]'::jsonb)) ELSE '{}'::jsonb END AS growth
    FROM configs
)
UPDATE settings SET value = jsonb_set(stripped.config, '{growth}', stripped.growth)::text, updated_at = NOW()
FROM stripped WHERE settings.key = stripped.key AND settings.value::jsonb -> 'growth' IS DISTINCT FROM stripped.growth;
