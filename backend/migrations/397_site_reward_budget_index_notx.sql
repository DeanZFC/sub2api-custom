-- Website and QQ share a daily cap. The old (app_id, created_at) index
-- cannot bound this query to one day without an app_id predicate.
CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_qq_bot_rewards_site_budget
    ON qq_bot_rewards (created_at) INCLUDE (amount)
    WHERE amount > 0;
