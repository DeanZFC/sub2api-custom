CREATE TABLE IF NOT EXISTS qq_bot_group_pets (
    app_id TEXT NOT NULL,
    sandbox BOOLEAN NOT NULL,
    group_id TEXT NOT NULL,
    preview_id TEXT NOT NULL,
    adopted BOOLEAN NOT NULL DEFAULT FALSE,
    profile JSONB NOT NULL,
    portrait BYTEA NOT NULL,
    state JSONB NOT NULL DEFAULT '{}',
    PRIMARY KEY (app_id, sandbox, group_id)
);

CREATE TABLE IF NOT EXISTS qq_bot_pet_actions (
    app_id TEXT NOT NULL,
    sandbox BOOLEAN NOT NULL,
    group_id TEXT NOT NULL,
    job_id TEXT NOT NULL REFERENCES qq_bot_jobs(id) ON DELETE CASCADE,
    member_id TEXT NOT NULL,
    action TEXT NOT NULL,
    reply TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (job_id),
    FOREIGN KEY (app_id, sandbox, group_id) REFERENCES qq_bot_group_pets(app_id, sandbox, group_id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS qq_bot_pet_actions_member
    ON qq_bot_pet_actions(app_id, sandbox, group_id, member_id, action, created_at DESC);

CREATE TABLE IF NOT EXISTS qq_bot_pet_friends (
    app_id TEXT NOT NULL,
    sandbox BOOLEAN NOT NULL,
    group_id TEXT NOT NULL,
    member_id TEXT NOT NULL,
    bond BIGINT NOT NULL,
    PRIMARY KEY (app_id, sandbox, group_id, member_id),
    FOREIGN KEY (app_id, sandbox, group_id) REFERENCES qq_bot_group_pets(app_id, sandbox, group_id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS qq_bot_pet_preview_leases (
    app_id TEXT NOT NULL,
    sandbox BOOLEAN NOT NULL,
    group_id TEXT NOT NULL,
    token TEXT NOT NULL,
    started_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (app_id, sandbox, group_id)
);
