-- Only new jobs have a known environment. Never assume an old event is live.
ALTER TABLE qq_bot_jobs ADD COLUMN IF NOT EXISTS conversation_sandbox BOOLEAN;
ALTER TABLE qq_bot_incoming_images ADD COLUMN IF NOT EXISTS conversation_sandbox BOOLEAN;
CREATE TABLE IF NOT EXISTS qq_bot_answer_feedback (
    app_id TEXT NOT NULL,
    sandbox BOOLEAN NOT NULL,
    group_id TEXT NOT NULL,
    job_id TEXT NOT NULL REFERENCES qq_bot_jobs(id) ON DELETE CASCADE,
    voter_hash TEXT NOT NULL,
    reason TEXT NOT NULL CHECK (reason IN ('helpful','off_topic','wrong','unresolved','verbose','interruption')),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (job_id, voter_hash)
);
CREATE INDEX IF NOT EXISTS qq_bot_answer_feedback_recent
    ON qq_bot_answer_feedback(app_id, sandbox, group_id, updated_at DESC);

-- Resolve the exact delivered answer without walking all messages in a group.
CREATE INDEX IF NOT EXISTS qq_bot_reference_answer
    ON qq_bot_message_references(source_job_id, created_at DESC)
    WHERE shareable AND NOT is_image;

-- Persist only reviewed, edited questions. No automatic learning from chats.
CREATE TABLE IF NOT EXISTS qq_bot_review_cases (
    id TEXT PRIMARY KEY,
    app_id TEXT NOT NULL,
    sandbox BOOLEAN NOT NULL,
    group_id TEXT NOT NULL,
    question TEXT NOT NULL CHECK (char_length(question) BETWEEN 1 AND 600),
    scene TEXT NOT NULL CHECK (scene IN ('direct','ambient','image')),
    expected TEXT NOT NULL CHECK (expected IN ('chat','silence','command','query','confirm','guide','web','ambient','memory','summary')),
    expected_text TEXT NOT NULL DEFAULT '' CHECK (char_length(expected_text) <= 120),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (app_id, sandbox, group_id, scene, question)
);
