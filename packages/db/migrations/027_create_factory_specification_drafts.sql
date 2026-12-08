-- +goose Up
-- +goose StatementBegin
CREATE TABLE IF NOT EXISTS factory_specification_drafts (
    id UUID PRIMARY KEY,
    organization_id UUID NOT NULL REFERENCES organizations(id),
    project_id UUID NOT NULL REFERENCES projects(id),
    repository_id UUID NOT NULL REFERENCES repositories(id),
    created_by UUID NOT NULL REFERENCES users(id),
    specification_sha256 TEXT NOT NULL,
    source_sha256 TEXT NOT NULL,
    payload TEXT NOT NULL,
    task_count INTEGER NOT NULL CHECK (task_count BETWEEN 1 AND 256),
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    UNIQUE (organization_id, project_id, repository_id, specification_sha256)
);
CREATE TABLE IF NOT EXISTS factory_specification_tasks (
    draft_id UUID NOT NULL REFERENCES factory_specification_drafts(id),
    task_id TEXT NOT NULL,
    ordinal INTEGER NOT NULL CHECK (ordinal >= 0),
    payload TEXT NOT NULL,
    PRIMARY KEY (draft_id, task_id),
    UNIQUE (draft_id, ordinal)
);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS factory_specification_tasks;
DROP TABLE IF EXISTS factory_specification_drafts;
-- +goose StatementEnd
