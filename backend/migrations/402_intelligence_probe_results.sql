-- Independent diagnostic observations never participate in intelligence holds.
CREATE TABLE intelligence_probe_results (
    id bigserial PRIMARY KEY,
    plan_id bigint NOT NULL REFERENCES scheduled_test_plans(id) ON DELETE CASCADE,
    account_id bigint NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    group_id bigint NOT NULL REFERENCES groups(id) ON DELETE CASCADE,
    model text NOT NULL,
    kind text NOT NULL CHECK (kind IN ('fingerprint','capability')),
    status text NOT NULL CHECK (status IN ('pass','fail','unknown','match','deviation')),
    reason text NOT NULL DEFAULT '',
    started_at timestamptz NOT NULL,
    finished_at timestamptz NOT NULL,
    detail jsonb NOT NULL DEFAULT '{}'::jsonb,
    created_at timestamptz NOT NULL DEFAULT now(),
    CHECK (finished_at >= started_at)
);
CREATE INDEX intelligence_probe_results_plan_recent ON intelligence_probe_results(plan_id, kind, finished_at DESC, id DESC);
CREATE INDEX intelligence_probe_results_public_recent ON intelligence_probe_results(group_id, model, finished_at DESC, id DESC);
