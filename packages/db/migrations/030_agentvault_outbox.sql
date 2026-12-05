-- +goose Up
CREATE TABLE IF NOT EXISTS agentvault_outbox (
    task_id TEXT PRIMARY KEY,
    project_id TEXT NOT NULL,
    repository_id TEXT NOT NULL,
    source TEXT NOT NULL CHECK (source IN ('web', 'voice', 'dev-plan')),
    created_ns BIGINT NOT NULL,
    destination_id TEXT NOT NULL,
    state TEXT NOT NULL DEFAULT 'pending' CHECK (state IN ('pending', 'delivered', 'dead')),
    attempts INTEGER NOT NULL DEFAULT 0 CHECK (attempts >= 0),
    next_attempt BIGINT NOT NULL DEFAULT 0,
    lease_until BIGINT NOT NULL DEFAULT 0,
    lease_token TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_agentvault_outbox_due ON agentvault_outbox (destination_id, project_id, state, next_attempt, lease_until);

-- +goose Down
DROP INDEX IF EXISTS idx_agentvault_outbox_due;
DROP TABLE IF EXISTS agentvault_outbox;
