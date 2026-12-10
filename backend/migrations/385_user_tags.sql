CREATE TABLE IF NOT EXISTS user_tags (
    id BIGSERIAL PRIMARY KEY,
    name VARCHAR(64) NOT NULL UNIQUE CHECK (btrim(name) <> ''),
    color VARCHAR(7) NOT NULL CHECK (color ~ '^#[0-9A-Fa-f]{6}$')
);

CREATE TABLE IF NOT EXISTS user_tag_members (
    user_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    tag_id BIGINT NOT NULL REFERENCES user_tags(id) ON DELETE CASCADE,
    PRIMARY KEY (user_id, tag_id)
);
CREATE INDEX IF NOT EXISTS idx_user_tag_members_tag ON user_tag_members(tag_id, user_id);

CREATE TABLE IF NOT EXISTS user_tag_group_rates (
    tag_id BIGINT NOT NULL REFERENCES user_tags(id) ON DELETE CASCADE,
    group_id BIGINT NOT NULL REFERENCES groups(id) ON DELETE CASCADE,
    rate_multiplier NUMERIC(10,4) NOT NULL CHECK (rate_multiplier > 0),
    PRIMARY KEY (tag_id, group_id)
);
CREATE INDEX IF NOT EXISTS idx_user_tag_group_rates_group ON user_tag_group_rates(group_id);

-- A personal rate wins, including when it is higher than all tag rates.
-- An RPM-only row is not a price. Equal tag prices use a stable tag ID.
CREATE OR REPLACE VIEW user_effective_group_rates AS
SELECT DISTINCT ON (user_id, group_id) user_id, group_id, rate_multiplier, tag_id, tag_name
FROM (
    SELECT user_id, group_id, rate_multiplier, NULL::bigint AS tag_id, NULL::text AS tag_name
    FROM user_group_rate_multipliers WHERE rate_multiplier IS NOT NULL
    UNION ALL
    SELECT m.user_id, r.group_id, r.rate_multiplier, t.id, t.name
    FROM user_tag_members m
    JOIN user_tags t ON t.id = m.tag_id
    JOIN user_tag_group_rates r ON r.tag_id = m.tag_id
) AS candidates
ORDER BY user_id, group_id, (tag_id IS NOT NULL), rate_multiplier, tag_id;
