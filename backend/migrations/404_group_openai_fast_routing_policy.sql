ALTER TABLE groups
    ADD COLUMN IF NOT EXISTS openai_fast_routing_policy VARCHAR(16) NOT NULL DEFAULT 'preserve'
        CHECK (openai_fast_routing_policy IN ('preserve', 'prefer_free', 'free_only'));

COMMENT ON COLUMN groups.openai_fast_routing_policy IS
    'Account routing for priority requests when free_openai_fast is enabled';

-- Preserve the durable cache invalidation backstop for admin or direct SQL edits.
CREATE OR REPLACE FUNCTION enqueue_group_auth_cache_invalidation()
RETURNS TRIGGER
LANGUAGE plpgsql
AS $$
DECLARE
    target_group_id BIGINT;
BEGIN
    target_group_id := OLD.id;
    IF TG_OP = 'UPDATE'
       AND OLD.status IS NOT DISTINCT FROM NEW.status
       AND OLD.is_exclusive IS NOT DISTINCT FROM NEW.is_exclusive
       AND OLD.allow_image_generation IS NOT DISTINCT FROM NEW.allow_image_generation
       AND OLD.platform IS NOT DISTINCT FROM NEW.platform
       AND OLD.subscription_type IS NOT DISTINCT FROM NEW.subscription_type
       AND OLD.rate_multiplier IS NOT DISTINCT FROM NEW.rate_multiplier
       AND OLD.peak_rate_enabled IS NOT DISTINCT FROM NEW.peak_rate_enabled
       AND OLD.peak_start IS NOT DISTINCT FROM NEW.peak_start
       AND OLD.peak_end IS NOT DISTINCT FROM NEW.peak_end
       AND OLD.peak_rate_multiplier IS NOT DISTINCT FROM NEW.peak_rate_multiplier
       AND OLD.cache_control_enabled IS NOT DISTINCT FROM NEW.cache_control_enabled
       AND OLD.cache_hit_rate_limit IS NOT DISTINCT FROM NEW.cache_hit_rate_limit
       AND OLD.profit_control_enabled IS NOT DISTINCT FROM NEW.profit_control_enabled
       AND OLD.profit_min_margin IS NOT DISTINCT FROM NEW.profit_min_margin
       AND OLD.profit_safety_buffer IS NOT DISTINCT FROM NEW.profit_safety_buffer
       AND OLD.force_openai_service_tier IS NOT DISTINCT FROM NEW.force_openai_service_tier
       AND OLD.force_openai_ultrafast IS NOT DISTINCT FROM NEW.force_openai_ultrafast
       AND OLD.force_openai_fast IS NOT DISTINCT FROM NEW.force_openai_fast
       AND OLD.free_openai_fast IS NOT DISTINCT FROM NEW.free_openai_fast
       AND OLD.openai_fast_routing_policy IS NOT DISTINCT FROM NEW.openai_fast_routing_policy
       AND OLD.free_openai_ultrafast IS NOT DISTINCT FROM NEW.free_openai_ultrafast
       AND OLD.deleted_at IS NOT DISTINCT FROM NEW.deleted_at THEN
        RETURN NEW;
    END IF;

    INSERT INTO auth_cache_invalidation_outbox (cache_key)
    SELECT api_key_cache_digest(k.key)
    FROM api_keys AS k
    WHERE (k.group_id = target_group_id OR k.fallback_group_id = target_group_id)
      AND k.deleted_at IS NULL
      AND k.key <> '';
    IF TG_OP = 'DELETE' THEN
        RETURN OLD;
    END IF;
    RETURN NEW;
END;
$$;
