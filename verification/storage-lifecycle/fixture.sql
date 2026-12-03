CREATE TABLE tasks(id uuid PRIMARY KEY); CREATE TABLE workspaces(id uuid PRIMARY KEY);
-- +goose Up
-- +goose StatementBegin
CREATE TABLE IF NOT EXISTS agent_runs (
    id                  UUID PRIMARY KEY,
    task_id             UUID NOT NULL REFERENCES tasks(id),
    workspace_id        UUID REFERENCES workspaces(id),
    agent_role          TEXT NOT NULL DEFAULT 'implementer',
    model               TEXT,
    provider            TEXT,
    status              TEXT NOT NULL DEFAULT 'pending',
    started_at          TIMESTAMPTZ,
    completed_at        TIMESTAMPTZ,
    prompt_tokens       INTEGER DEFAULT 0,
    completion_tokens   INTEGER DEFAULT 0,
    total_cost          DECIMAL(10,6) DEFAULT 0,
    error_message       TEXT,
    summary             TEXT,
    metadata            JSONB DEFAULT '{}',
    created_at          TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at          TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_agent_runs_task_id ON agent_runs(task_id);
CREATE INDEX IF NOT EXISTS idx_agent_runs_workspace_id ON agent_runs(workspace_id);
CREATE INDEX IF NOT EXISTS idx_agent_runs_status ON agent_runs(status);
CREATE INDEX IF NOT EXISTS idx_agent_runs_created_at ON agent_runs(created_at);
-- +goose StatementEnd


-- +goose Up
-- +goose StatementBegin
-- A lease records *observable worker liveness*; expiry does not authorize replay.
-- The runner may have performed external side effects before losing its lease.
ALTER TABLE agent_runs ADD COLUMN execution_lease_token TEXT;
ALTER TABLE agent_runs ADD COLUMN execution_lease_expires_at TIMESTAMPTZ;
ALTER TABLE agent_runs ADD COLUMN execution_heartbeat_at TIMESTAMPTZ;
ALTER TABLE agent_runs ADD COLUMN recovery_review_required_at TIMESTAMPTZ;

CREATE INDEX IF NOT EXISTS idx_agent_runs_liveness_review
  ON agent_runs (status, execution_lease_expires_at)
  WHERE execution_lease_token IS NOT NULL AND recovery_review_required_at IS NULL;
-- +goose StatementEnd


INSERT INTO tasks VALUES ('00000000-0000-0000-0000-000000000010');
INSERT INTO agent_runs(id,task_id,status,execution_lease_token,execution_lease_expires_at) VALUES ('00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000010','running','lease',now()+interval '1 hour'),('00000000-0000-0000-0000-000000000002','00000000-0000-0000-0000-000000000010','running','other',now()+interval '1 hour');
