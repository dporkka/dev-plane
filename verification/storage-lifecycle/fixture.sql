-- +goose Up
-- +goose StatementBegin
CREATE TABLE IF NOT EXISTS organizations (
    id          UUID PRIMARY KEY,
    name        TEXT NOT NULL,
    slug        TEXT NOT NULL UNIQUE,
    plan        TEXT NOT NULL DEFAULT 'free',
    settings    JSONB DEFAULT '{}',
    created_at  TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    deleted_at  TIMESTAMPTZ
);

CREATE INDEX IF NOT EXISTS idx_organizations_slug ON organizations(slug);
CREATE INDEX IF NOT EXISTS idx_organizations_deleted_at ON organizations(deleted_at);
-- +goose StatementEnd


-- +goose Up
-- +goose StatementBegin
CREATE TABLE IF NOT EXISTS users (
    id              UUID PRIMARY KEY,
    organization_id UUID NOT NULL REFERENCES organizations(id),
    email           TEXT NOT NULL,
    name            TEXT,
    avatar_url      TEXT,
    role            TEXT NOT NULL DEFAULT 'member',
    github_id       TEXT,
    github_username TEXT,
    settings        JSONB DEFAULT '{}',
    created_at      TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    deleted_at      TIMESTAMPTZ,
    UNIQUE(organization_id, email)
);

CREATE INDEX IF NOT EXISTS idx_users_organization_id ON users(organization_id);
CREATE INDEX IF NOT EXISTS idx_users_email ON users(email);
CREATE INDEX IF NOT EXISTS idx_users_github_id ON users(github_id);
CREATE INDEX IF NOT EXISTS idx_users_deleted_at ON users(deleted_at);
-- +goose StatementEnd


-- +goose Up
-- +goose StatementBegin
CREATE TABLE IF NOT EXISTS projects (
    id              UUID PRIMARY KEY,
    organization_id UUID NOT NULL REFERENCES organizations(id),
    name            TEXT NOT NULL,
    slug            TEXT NOT NULL,
    description     TEXT,
    settings        JSONB DEFAULT '{}',
    created_at      TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    deleted_at      TIMESTAMPTZ,
    UNIQUE(organization_id, slug)
);

CREATE INDEX IF NOT EXISTS idx_projects_organization_id ON projects(organization_id);
CREATE INDEX IF NOT EXISTS idx_projects_slug ON projects(slug);
CREATE INDEX IF NOT EXISTS idx_projects_deleted_at ON projects(deleted_at);
-- +goose StatementEnd


-- +goose Up
-- +goose StatementBegin
CREATE TABLE IF NOT EXISTS repositories (
    id                  UUID PRIMARY KEY,
    project_id          UUID NOT NULL REFERENCES projects(id),
    github_id           BIGINT,
    owner               TEXT NOT NULL,
    name                TEXT NOT NULL,
    full_name           TEXT NOT NULL,
    clone_url           TEXT NOT NULL,
    default_branch      TEXT NOT NULL DEFAULT 'main',
    private             BOOLEAN NOT NULL DEFAULT false,
    connection_status   TEXT NOT NULL DEFAULT 'pending',
    last_synced_at      TIMESTAMPTZ,
    webhook_secret      TEXT,
    settings            JSONB DEFAULT '{}',
    created_at          TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at          TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    deleted_at          TIMESTAMPTZ,
    UNIQUE(project_id, full_name)
);

CREATE INDEX IF NOT EXISTS idx_repositories_project_id ON repositories(project_id);
CREATE INDEX IF NOT EXISTS idx_repositories_full_name ON repositories(full_name);
CREATE INDEX IF NOT EXISTS idx_repositories_connection_status ON repositories(connection_status);
CREATE INDEX IF NOT EXISTS idx_repositories_deleted_at ON repositories(deleted_at);
-- +goose StatementEnd


-- +goose Up
-- +goose StatementBegin
CREATE TABLE IF NOT EXISTS workspaces (
    id                  UUID PRIMARY KEY,
    repository_id       UUID NOT NULL REFERENCES repositories(id),
    task_id             UUID,
    name                TEXT NOT NULL,
    branch              TEXT NOT NULL,
    base_branch         TEXT NOT NULL DEFAULT 'main',
    worktree_path       TEXT,
    runtime_provider    TEXT NOT NULL DEFAULT 'docker',
    runtime_session_id  TEXT,
    status              TEXT NOT NULL DEFAULT 'pending',
    preview_url         TEXT,
    settings            JSONB DEFAULT '{}',
    created_at          TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at          TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    deleted_at          TIMESTAMPTZ
);

CREATE INDEX IF NOT EXISTS idx_workspaces_repository_id ON workspaces(repository_id);
CREATE INDEX IF NOT EXISTS idx_workspaces_task_id ON workspaces(task_id);
CREATE INDEX IF NOT EXISTS idx_workspaces_status ON workspaces(status);
CREATE INDEX IF NOT EXISTS idx_workspaces_deleted_at ON workspaces(deleted_at);
-- +goose StatementEnd


-- +goose Up
-- +goose StatementBegin
CREATE TABLE IF NOT EXISTS tasks (
    id                      UUID PRIMARY KEY,
    project_id              UUID NOT NULL REFERENCES projects(id),
    repository_id           UUID NOT NULL REFERENCES repositories(id),
    workspace_id            UUID REFERENCES workspaces(id),
    created_by              UUID NOT NULL REFERENCES users(id),
    source                  TEXT NOT NULL DEFAULT 'web',
    source_id               TEXT,
    title                   TEXT NOT NULL,
    description             TEXT,
    status                  TEXT NOT NULL DEFAULT 'backlog',
    priority                TEXT NOT NULL DEFAULT 'medium',
    risk_level              TEXT NOT NULL DEFAULT 'low',
    target_branch           TEXT NOT NULL DEFAULT 'main',
    spec                    JSONB,
    acceptance_criteria     JSONB DEFAULT '[]',
    max_cost                DECIMAL(10,4),
    max_runtime_minutes     INTEGER DEFAULT 60,
    approval_requirements   JSONB DEFAULT '[]',
    metadata                JSONB DEFAULT '{}',
    started_at              TIMESTAMPTZ,
    completed_at            TIMESTAMPTZ,
    created_at              TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at              TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    deleted_at              TIMESTAMPTZ
);

CREATE INDEX IF NOT EXISTS idx_tasks_project_id ON tasks(project_id);
CREATE INDEX IF NOT EXISTS idx_tasks_repository_id ON tasks(repository_id);
CREATE INDEX IF NOT EXISTS idx_tasks_workspace_id ON tasks(workspace_id);
CREATE INDEX IF NOT EXISTS idx_tasks_created_by ON tasks(created_by);
CREATE INDEX IF NOT EXISTS idx_tasks_status ON tasks(status);
CREATE INDEX IF NOT EXISTS idx_tasks_priority ON tasks(priority);
CREATE INDEX IF NOT EXISTS idx_tasks_created_at ON tasks(created_at);
CREATE INDEX IF NOT EXISTS idx_tasks_deleted_at ON tasks(deleted_at);
-- +goose StatementEnd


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


INSERT INTO organizations(id,name,slug) VALUES ('00000000-0000-0000-0000-000000000020','Fixture org','fixture'),('00000000-0000-0000-0000-000000000030','Other fixture org','other');
INSERT INTO users(id,organization_id,email) VALUES ('00000000-0000-0000-0000-000000000023','00000000-0000-0000-0000-000000000020','fixture@example.invalid');
INSERT INTO projects(id,organization_id,name,slug) VALUES ('00000000-0000-0000-0000-000000000021','00000000-0000-0000-0000-000000000020','Fixture','fixture'),('00000000-0000-0000-0000-000000000031','00000000-0000-0000-0000-000000000030','Other','other');
INSERT INTO repositories(id,project_id,owner,name,full_name,clone_url) VALUES ('00000000-0000-0000-0000-000000000022','00000000-0000-0000-0000-000000000021','fixture','repo','fixture/repo','https://example.invalid/repo'),('00000000-0000-0000-0000-000000000032','00000000-0000-0000-0000-000000000031','other','repo','other/repo','https://example.invalid/other');
INSERT INTO tasks(id,project_id,repository_id,created_by,title) VALUES ('00000000-0000-0000-0000-000000000010','00000000-0000-0000-0000-000000000021','00000000-0000-0000-0000-000000000022','00000000-0000-0000-0000-000000000023','Fixture');
INSERT INTO agent_runs(id,task_id,status,execution_lease_token,execution_lease_expires_at) VALUES ('00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000010','running','lease',now()+interval '1 hour'),('00000000-0000-0000-0000-000000000002','00000000-0000-0000-0000-000000000010','running','other',now()+interval '1 hour');
