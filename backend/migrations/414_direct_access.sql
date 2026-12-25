-- The endpoint and all grants are private. Do not expose them in public settings.
CREATE TABLE IF NOT EXISTS direct_access_config (
    singleton BOOLEAN PRIMARY KEY DEFAULT TRUE CHECK (singleton),
    enabled BOOLEAN NOT NULL DEFAULT FALSE,
    endpoint TEXT NOT NULL DEFAULT '',
    max_ips INTEGER NOT NULL DEFAULT 5 CHECK (max_ips BETWEEN 1 AND 20),
    instructions TEXT NOT NULL DEFAULT '',
    CHECK (NOT enabled OR endpoint <> '')
);
INSERT INTO direct_access_config (singleton) VALUES (TRUE) ON CONFLICT DO NOTHING;

-- Replacing or revoking a grant retains the original decision and its reviewer.
CREATE TABLE IF NOT EXISTS direct_access_requests (
    id BIGSERIAL PRIMARY KEY,
    user_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    previous_id BIGINT,
    previous_ips TEXT[] NOT NULL DEFAULT '{}',
    ips TEXT[] NOT NULL CHECK (cardinality(ips) BETWEEN 1 AND 20),
    reason TEXT NOT NULL,
    status TEXT NOT NULL DEFAULT 'pending' CHECK (status IN
        ('pending', 'approved', 'rejected', 'withdrawn', 'superseded', 'revoked')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT statement_timestamp(),
    reviewer_id BIGINT REFERENCES users(id) ON DELETE SET NULL,
    reviewed_at TIMESTAMPTZ,
    note TEXT NOT NULL DEFAULT '',
    revoked_by BIGINT REFERENCES users(id) ON DELETE SET NULL,
    revoked_at TIMESTAMPTZ,
    revoke_reason TEXT NOT NULL DEFAULT '',
    UNIQUE (user_id, id),
    FOREIGN KEY (user_id, previous_id) REFERENCES direct_access_requests(user_id, id)
);

CREATE UNIQUE INDEX IF NOT EXISTS direct_access_one_pending
    ON direct_access_requests (user_id) WHERE status = 'pending';
CREATE UNIQUE INDEX IF NOT EXISTS direct_access_one_approved
    ON direct_access_requests (user_id) WHERE status = 'approved';
CREATE INDEX IF NOT EXISTS direct_access_requests_latest
    ON direct_access_requests (user_id, (COALESCE(revoked_at, reviewed_at, created_at)) DESC, id DESC);
CREATE INDEX IF NOT EXISTS direct_access_requests_status_id
    ON direct_access_requests (status, id DESC);
CREATE INDEX IF NOT EXISTS direct_access_requests_ips
    ON direct_access_requests USING GIN (ips);

-- Only the current grant is represented here. Change the rows in the same
-- transaction as the approval decision so the gateway sees an atomic switch.
CREATE TABLE IF NOT EXISTS direct_access_grants (
    user_id BIGINT NOT NULL,
    request_id BIGINT NOT NULL,
    ip INET NOT NULL CHECK (family(ip) = 4 AND masklen(ip) = 32),
    PRIMARY KEY (user_id, ip),
    FOREIGN KEY (user_id, request_id) REFERENCES direct_access_requests(user_id, id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS direct_access_grants_ip ON direct_access_grants (ip, user_id);
