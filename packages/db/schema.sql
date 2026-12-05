-- AI Dev Control Plane — Complete Database Schema
-- Portable SQL compatible with both SQLite and Postgres
-- UUIDs generated in application layer (no gen_random_uuid() dependency)
-- JSON columns: use JSONB for Postgres, TEXT for SQLite (handled by adapter layer)
-- Timestamps: use TIMESTAMPTZ for Postgres, handled via adapter for SQLite

-- =====================================================
-- 1. organizations
-- =====================================================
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

-- =====================================================
-- 2. users
-- =====================================================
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

-- =====================================================
-- 3. projects
-- =====================================================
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

-- =====================================================
-- 4. repositories
-- =====================================================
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

-- =====================================================
-- 5. workspaces
-- =====================================================
CREATE TABLE IF NOT EXISTS workspaces (
    id                  UUID PRIMARY KEY,
    repository_id       UUID NOT NULL REFERENCES repositories(id),
    task_id             UUID REFERENCES tasks(id),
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

-- =====================================================
-- 6. tasks
-- =====================================================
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

-- =====================================================
-- 7. agent_runs
-- =====================================================
CREATE TABLE IF NOT EXISTS agent_runs (
    id                  UUID PRIMARY KEY,
    task_id             UUID NOT NULL REFERENCES tasks(id),
    workspace_id        UUID REFERENCES workspaces(id),
    agent_role          TEXT NOT NULL DEFAULT 'implementer',
    model               TEXT,
    provider            TEXT,
    status              TEXT NOT NULL DEFAULT 'pending',
    execution_lease_token TEXT,
    execution_lease_expires_at TIMESTAMPTZ,
    execution_heartbeat_at TIMESTAMPTZ,
    recovery_review_required_at TIMESTAMPTZ,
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
CREATE INDEX IF NOT EXISTS idx_agent_runs_liveness_review ON agent_runs(status, execution_lease_expires_at) WHERE execution_lease_token IS NOT NULL AND recovery_review_required_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_agent_runs_created_at ON agent_runs(created_at);

-- =====================================================
-- 8. agent_steps
-- =====================================================
CREATE TABLE IF NOT EXISTS agent_steps (
    id              UUID PRIMARY KEY,
    agent_run_id    UUID NOT NULL REFERENCES agent_runs(id),
    step_number     INTEGER NOT NULL,
    step_type       TEXT NOT NULL,
    status          TEXT NOT NULL DEFAULT 'pending',
    content         TEXT,
    tool_name       TEXT,
    tool_input      JSONB,
    tool_output     JSONB,
    command         TEXT,
    command_output  TEXT,
    exit_code       INTEGER,
    file_path       TEXT,
    diff            TEXT,
    cost            DECIMAL(10,6) DEFAULT 0,
    latency_ms      INTEGER DEFAULT 0,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_agent_steps_agent_run_id ON agent_steps(agent_run_id);
CREATE INDEX IF NOT EXISTS idx_agent_steps_step_number ON agent_steps(agent_run_id, step_number);
CREATE INDEX IF NOT EXISTS idx_agent_steps_status ON agent_steps(status);
CREATE INDEX IF NOT EXISTS idx_agent_steps_created_at ON agent_steps(created_at);

-- =====================================================
-- 8a. review_reports
-- =====================================================
CREATE TABLE IF NOT EXISTS review_reports (
    id              UUID PRIMARY KEY,
    run_id          UUID NOT NULL UNIQUE REFERENCES agent_runs(id) ON DELETE CASCADE,
    summary         TEXT NOT NULL,
    findings        JSONB DEFAULT '[]',
    risk_level      TEXT NOT NULL,
    approvable      BOOLEAN NOT NULL DEFAULT false,
    suggestions     JSONB DEFAULT '[]',
    test_coverage   TEXT NOT NULL DEFAULT '',
    security_notes  TEXT NOT NULL DEFAULT '',
    diff_summary    JSONB DEFAULT '{}',
    created_at      TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_review_reports_run_id ON review_reports(run_id);
CREATE INDEX IF NOT EXISTS idx_review_reports_risk_level ON review_reports(risk_level);
CREATE INDEX IF NOT EXISTS idx_review_reports_created_at ON review_reports(created_at);

-- =====================================================
-- 8b. pull_requests
-- =====================================================
CREATE TABLE IF NOT EXISTS pull_requests (
    id              UUID PRIMARY KEY,
    task_id         UUID NOT NULL REFERENCES tasks(id),
    run_id          UUID REFERENCES agent_runs(id),
    repository_id   UUID NOT NULL REFERENCES repositories(id),
    number          INTEGER NOT NULL,
    title           TEXT NOT NULL,
    body            TEXT,
    branch          TEXT NOT NULL,
    base_branch     TEXT NOT NULL,
    url             TEXT NOT NULL,
    state           TEXT NOT NULL DEFAULT 'open',
    draft           BOOLEAN NOT NULL DEFAULT false,
    created_by      UUID NOT NULL REFERENCES users(id),
    merged_at       TIMESTAMPTZ,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    UNIQUE(repository_id, number)
);

CREATE INDEX IF NOT EXISTS idx_pull_requests_task_id ON pull_requests(task_id);
CREATE INDEX IF NOT EXISTS idx_pull_requests_repository_id ON pull_requests(repository_id);
CREATE INDEX IF NOT EXISTS idx_pull_requests_state ON pull_requests(state);
CREATE INDEX IF NOT EXISTS idx_pull_requests_created_at ON pull_requests(created_at);

-- =====================================================
-- 8c. deployments
-- =====================================================
CREATE TABLE IF NOT EXISTS deployments (
    id              UUID PRIMARY KEY,
    task_id         UUID NOT NULL REFERENCES tasks(id),
    environment     TEXT NOT NULL,
    ref             TEXT NOT NULL,
    provider        TEXT NOT NULL DEFAULT 'github',
    external_id     TEXT,
    status          TEXT NOT NULL DEFAULT 'pending',
    url             TEXT,
    metadata        JSONB DEFAULT '{}',
    created_at      TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_deployments_task_id ON deployments(task_id);

-- =====================================================
-- 9. approvals
-- =====================================================
CREATE TABLE IF NOT EXISTS approvals (
    id              UUID PRIMARY KEY,
    task_id         UUID NOT NULL REFERENCES tasks(id),
    agent_run_id    UUID REFERENCES agent_runs(id),
    approval_type   TEXT NOT NULL,
    requested_by    UUID NOT NULL REFERENCES users(id),
    requested_at    TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    responded_by    UUID REFERENCES users(id),
    response        TEXT,
    response_note   TEXT,
    responded_at    TIMESTAMPTZ,
    expires_at      TIMESTAMPTZ,
    metadata        JSONB DEFAULT '{}',
    created_at      TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_approvals_task_id ON approvals(task_id);
CREATE INDEX IF NOT EXISTS idx_approvals_agent_run_id ON approvals(agent_run_id);
CREATE INDEX IF NOT EXISTS idx_approvals_requested_by ON approvals(requested_by);
CREATE INDEX IF NOT EXISTS idx_approvals_response ON approvals(response);
CREATE INDEX IF NOT EXISTS idx_approvals_created_at ON approvals(created_at);

-- =====================================================
-- 10. policies
-- =====================================================
CREATE TABLE IF NOT EXISTS policies (
    id              UUID PRIMARY KEY,
    organization_id UUID NOT NULL REFERENCES organizations(id),
    project_id      UUID REFERENCES projects(id),
    name            TEXT NOT NULL,
    resource_type   TEXT NOT NULL,
    action          TEXT NOT NULL,
    effect          TEXT NOT NULL,
    conditions      JSONB DEFAULT '{}',
    priority        INTEGER DEFAULT 100,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_policies_organization_id ON policies(organization_id);
CREATE INDEX IF NOT EXISTS idx_policies_project_id ON policies(project_id);
CREATE INDEX IF NOT EXISTS idx_policies_resource_type ON policies(resource_type);
CREATE INDEX IF NOT EXISTS idx_policies_effect ON policies(effect);
CREATE INDEX IF NOT EXISTS idx_policies_created_at ON policies(created_at);

-- =====================================================
-- 11. audit_logs
-- =====================================================
CREATE TABLE IF NOT EXISTS audit_logs (
    id              UUID PRIMARY KEY,
    organization_id UUID NOT NULL REFERENCES organizations(id),
    actor_type      TEXT NOT NULL,
    actor_id        UUID,
    action          TEXT NOT NULL,
    resource_type   TEXT NOT NULL,
    resource_id     UUID,
    details         JSONB DEFAULT '{}',
    ip_address      TEXT,
    user_agent      TEXT,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_audit_logs_organization_id ON audit_logs(organization_id);
CREATE INDEX IF NOT EXISTS idx_audit_logs_actor_id ON audit_logs(actor_id);
CREATE INDEX IF NOT EXISTS idx_audit_logs_action ON audit_logs(action);
CREATE INDEX IF NOT EXISTS idx_audit_logs_resource_type ON audit_logs(resource_type);
CREATE INDEX IF NOT EXISTS idx_audit_logs_created_at ON audit_logs(created_at);

-- =====================================================
-- 12. model_usage
-- =====================================================
CREATE TABLE IF NOT EXISTS model_usage (
    id                  UUID PRIMARY KEY,
    agent_run_id        UUID REFERENCES agent_runs(id),
    task_id             UUID NOT NULL REFERENCES tasks(id),
    model               TEXT NOT NULL,
    provider            TEXT NOT NULL,
    prompt_tokens       INTEGER NOT NULL DEFAULT 0,
    completion_tokens   INTEGER NOT NULL DEFAULT 0,
    total_tokens        INTEGER NOT NULL DEFAULT 0,
    cost                DECIMAL(10,6) NOT NULL DEFAULT 0,
    latency_ms          INTEGER DEFAULT 0,
    success             BOOLEAN NOT NULL DEFAULT true,
    requested_model TEXT,
    reported_model TEXT,
    reported_provider TEXT,
    provider_request_id TEXT,
    usage_status TEXT NOT NULL DEFAULT 'legacy',
    reported_input_tokens BIGINT,
    reported_output_tokens BIGINT,
    reported_total_tokens BIGINT,
    cached_input_tokens BIGINT,
    reasoning_tokens BIGINT,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_model_usage_agent_run_id ON model_usage(agent_run_id);
CREATE INDEX IF NOT EXISTS idx_model_usage_task_id ON model_usage(task_id);
CREATE INDEX IF NOT EXISTS idx_model_usage_model ON model_usage(model);
CREATE INDEX IF NOT EXISTS idx_model_usage_created_at ON model_usage(created_at);

-- =====================================================
-- 13. agent_messages
-- =====================================================
CREATE TABLE IF NOT EXISTS agent_messages (
    id              UUID PRIMARY KEY,
    task_id         UUID NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
    agent_run_id    UUID REFERENCES agent_runs(id) ON DELETE SET NULL,
    from_agent      TEXT NOT NULL,
    to_agent        TEXT NOT NULL,
    message_type    TEXT NOT NULL,
    content         TEXT NOT NULL,
    metadata        JSONB DEFAULT '{}',
    consumed_at     TIMESTAMPTZ,
    consumed_by_run_id UUID REFERENCES agent_runs(id) ON DELETE SET NULL,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_agent_messages_task_id ON agent_messages(task_id);
CREATE INDEX IF NOT EXISTS idx_agent_messages_run_id ON agent_messages(agent_run_id);
CREATE INDEX IF NOT EXISTS idx_agent_messages_to_agent ON agent_messages(to_agent);
CREATE INDEX IF NOT EXISTS idx_agent_messages_type ON agent_messages(message_type);
CREATE INDEX IF NOT EXISTS idx_agent_messages_consumed_at ON agent_messages(consumed_at);
CREATE INDEX IF NOT EXISTS idx_agent_messages_consumed_by_run_id ON agent_messages(consumed_by_run_id);
CREATE INDEX IF NOT EXISTS idx_agent_messages_created_at ON agent_messages(created_at);

-- =====================================================
-- 14. integrations
-- =====================================================
CREATE TABLE IF NOT EXISTS integrations (
    id                  UUID PRIMARY KEY,
    organization_id     UUID NOT NULL REFERENCES organizations(id),
    integration_type    TEXT NOT NULL,
    display_name        TEXT NOT NULL,
    config              JSONB DEFAULT '{}',
    credentials_encrypted TEXT,
    status              TEXT NOT NULL DEFAULT 'pending',
    webhook_url         TEXT,
    last_synced_at      TIMESTAMPTZ,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at          TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    deleted_at          TIMESTAMPTZ,
    UNIQUE(organization_id, integration_type)
);

CREATE INDEX IF NOT EXISTS idx_integrations_organization_id ON integrations(organization_id);
CREATE INDEX IF NOT EXISTS idx_integrations_status ON integrations(status);
CREATE INDEX IF NOT EXISTS idx_integrations_deleted_at ON integrations(deleted_at);

-- =====================================================
-- 15. budgets
-- =====================================================
CREATE TABLE IF NOT EXISTS budgets (
    id                      UUID PRIMARY KEY,
    organization_id         UUID NOT NULL REFERENCES organizations(id),
    project_id              UUID REFERENCES projects(id),
    task_id                 UUID REFERENCES tasks(id),
    type                    TEXT NOT NULL,
    period                  TEXT NOT NULL,
    max_cost                DECIMAL(10,4),
    max_runtime_minutes     INTEGER DEFAULT 0,
    max_model_calls         INTEGER DEFAULT 0,
    max_tool_calls          INTEGER DEFAULT 0,
    max_shell_commands      INTEGER DEFAULT 0,
    max_concurrent_agents   INTEGER DEFAULT 0,
    max_daily_spend         DECIMAL(10,4),
    notifications           JSONB DEFAULT '{}',
    created_at              TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at              TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_budgets_organization_id ON budgets(organization_id);
CREATE INDEX IF NOT EXISTS idx_budgets_project_id ON budgets(project_id);
CREATE INDEX IF NOT EXISTS idx_budgets_task_id ON budgets(task_id);
CREATE INDEX IF NOT EXISTS idx_budgets_type ON budgets(type);
CREATE INDEX IF NOT EXISTS idx_budgets_created_at ON budgets(created_at);

-- =====================================================
-- 16. secret storage
-- =====================================================
CREATE TABLE IF NOT EXISTS secret_references (
    id              UUID PRIMARY KEY,
    organization_id UUID NOT NULL REFERENCES organizations(id),
    project_id      UUID REFERENCES projects(id),
    name            TEXT NOT NULL,
    scope           TEXT NOT NULL,
    provider        TEXT NOT NULL,
    key_path        TEXT NOT NULL,
    description     TEXT,
    last_rotated_at TIMESTAMPTZ,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    deleted_at      TIMESTAMPTZ
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_secret_refs_org_project_name_scope
    ON secret_references(organization_id, COALESCE(project_id, '00000000-0000-0000-0000-000000000000'), name, scope)
    WHERE deleted_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_secret_refs_org ON secret_references(organization_id);
CREATE INDEX IF NOT EXISTS idx_secret_refs_project ON secret_references(project_id);
CREATE INDEX IF NOT EXISTS idx_secret_refs_scope ON secret_references(scope);
CREATE INDEX IF NOT EXISTS idx_secret_refs_deleted_at ON secret_references(deleted_at);

CREATE TABLE IF NOT EXISTS secret_values (
    id                  UUID PRIMARY KEY,
    secret_reference_id UUID NOT NULL REFERENCES secret_references(id) ON DELETE CASCADE,
    version             INTEGER NOT NULL,
    key_id              TEXT NOT NULL,
    ciphertext          TEXT NOT NULL,
    active              BOOLEAN NOT NULL DEFAULT true,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    rotated_at          TIMESTAMPTZ,
    UNIQUE(secret_reference_id, version)
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_secret_values_active
    ON secret_values(secret_reference_id)
    WHERE active = true;
CREATE INDEX IF NOT EXISTS idx_secret_values_reference ON secret_values(secret_reference_id);
CREATE INDEX IF NOT EXISTS idx_secret_values_key_id ON secret_values(key_id);

-- =====================================================
-- 17. project_configs
-- =====================================================
CREATE TABLE IF NOT EXISTS project_configs (
    id UUID PRIMARY KEY,
    repository_id UUID NOT NULL REFERENCES repositories(id),
    package_manager TEXT,
    framework TEXT,
    test_command TEXT,
    lint_command TEXT,
    typecheck_command TEXT,
    dev_command TEXT,
    build_command TEXT,
    has_dockerfile BOOLEAN DEFAULT false,
    has_devcontainer BOOLEAN DEFAULT false,
    detected_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_project_configs_repo_id ON project_configs(repository_id);

-- =====================================================
-- 18. task_specs
-- =====================================================
CREATE TABLE IF NOT EXISTS task_specs (
    id UUID PRIMARY KEY,
    task_id UUID NOT NULL UNIQUE REFERENCES tasks(id) ON DELETE CASCADE,
    summary TEXT,
    problem_statement TEXT,
    implementation_plan JSONB DEFAULT '[]',
    files_to_change JSONB DEFAULT '[]',
    files_to_create JSONB DEFAULT '[]',
    acceptance_criteria JSONB DEFAULT '[]',
    test_plan TEXT,
    risk_assessment TEXT,
    rollback_plan TEXT,
    required_approvals JSONB DEFAULT '[]',
    estimated_cost DECIMAL(10,6),
    recommended_agent TEXT,
    generated_by TEXT,
    generated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_task_specs_task_id ON task_specs(task_id);

-- =====================================================
-- 19. detection_results
-- =====================================================
CREATE TABLE IF NOT EXISTS detection_results (
    id UUID PRIMARY KEY,
    repository_id UUID NOT NULL REFERENCES repositories(id),
    workspace_id UUID REFERENCES workspaces(id),
    package_manager TEXT,
    framework TEXT,
    test_command TEXT,
    lint_command TEXT,
    typecheck_command TEXT,
    dev_command TEXT,
    build_command TEXT,
    has_dockerfile BOOLEAN DEFAULT false,
    has_devcontainer BOOLEAN DEFAULT false,
    raw_output TEXT,
    detected_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_detection_results_repo ON detection_results(repository_id);


-- =====================================================
-- 23. durable work items and verification evidence
-- =====================================================
CREATE TABLE IF NOT EXISTS work_items (
    id          TEXT PRIMARY KEY,
    repository  TEXT NOT NULL,
    state       TEXT NOT NULL,
    claimed_by  TEXT,
    lease_until TIMESTAMPTZ,
    payload     JSONB NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_work_items_repository_state ON work_items(repository, state);
CREATE INDEX IF NOT EXISTS idx_work_items_lease_until ON work_items(lease_until);

CREATE TABLE IF NOT EXISTS evidence_bundles (
    work_item_id TEXT NOT NULL,
    head_sha     TEXT NOT NULL,
    base_sha     TEXT NOT NULL,
    payload      JSONB NOT NULL,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (work_item_id, head_sha)
);

CREATE INDEX IF NOT EXISTS idx_evidence_bundles_work_item_id ON evidence_bundles(work_item_id);
CREATE INDEX IF NOT EXISTS idx_evidence_bundles_head_sha ON evidence_bundles(head_sha);

-- =====================================================
-- 24. provider-neutral agent runtime threads
-- =====================================================
CREATE TABLE IF NOT EXISTS agent_threads (
    id                 TEXT PRIMARY KEY,
    workspace_id       TEXT NOT NULL,
    provider           TEXT NOT NULL,
    provider_thread_id TEXT,
    model              TEXT,
    status             TEXT NOT NULL,
    payload            JSONB NOT NULL,
    created_at         TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at         TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_agent_threads_provider_native
    ON agent_threads(provider, provider_thread_id)
    WHERE provider_thread_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_agent_threads_workspace_id ON agent_threads(workspace_id);
CREATE INDEX IF NOT EXISTS idx_agent_threads_status ON agent_threads(status);

CREATE TABLE IF NOT EXISTS agent_turns (
    id               TEXT PRIMARY KEY,
    thread_id        TEXT NOT NULL REFERENCES agent_threads(id) ON DELETE CASCADE,
    provider_turn_id TEXT,
    status           TEXT NOT NULL,
    payload          JSONB NOT NULL,
    started_at       TIMESTAMPTZ,
    completed_at     TIMESTAMPTZ,
    created_at       TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at       TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_agent_turns_provider_native
    ON agent_turns(thread_id, provider_turn_id)
    WHERE provider_turn_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_agent_turns_thread_id ON agent_turns(thread_id);
CREATE INDEX IF NOT EXISTS idx_agent_turns_status ON agent_turns(status);

CREATE TABLE IF NOT EXISTS agent_items (
    id               TEXT PRIMARY KEY,
    thread_id        TEXT NOT NULL REFERENCES agent_threads(id) ON DELETE CASCADE,
    turn_id          TEXT NOT NULL REFERENCES agent_turns(id) ON DELETE CASCADE,
    provider_item_id TEXT,
    item_type        TEXT NOT NULL,
    status           TEXT NOT NULL,
    payload          JSONB NOT NULL,
    created_at       TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at       TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_agent_items_provider_native
    ON agent_items(turn_id, provider_item_id)
    WHERE provider_item_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_agent_items_thread_id ON agent_items(thread_id);
CREATE INDEX IF NOT EXISTS idx_agent_items_turn_id ON agent_items(turn_id);
CREATE INDEX IF NOT EXISTS idx_agent_items_type ON agent_items(item_type);
CREATE INDEX IF NOT EXISTS idx_agent_items_status ON agent_items(status);

-- Review-only factory specification drafts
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

-- Append-only specification review receipts (no execution authority)
CREATE TABLE IF NOT EXISTS factory_specification_reviews (
    id UUID PRIMARY KEY,
    draft_id UUID NOT NULL REFERENCES factory_specification_drafts(id),
    actor_id UUID NOT NULL REFERENCES users(id),
    specification_sha256 TEXT NOT NULL,
    decision TEXT NOT NULL CHECK (decision IN ('approve','revoke')),
    approval_id UUID REFERENCES factory_specification_reviews(id),
    max_spend_microusd BIGINT NOT NULL DEFAULT 0 CHECK (max_spend_microusd = 0),
    created_at TEXT NOT NULL,
    UNIQUE (draft_id, decision),
    CHECK ((decision = 'approve' AND approval_id IS NULL) OR (decision = 'revoke' AND approval_id IS NOT NULL))
);

-- Conservative per-attempt reservation ledger
CREATE TABLE IF NOT EXISTS model_attempt_authorities (
    run_id UUID PRIMARY KEY REFERENCES agent_runs(id),
    organization_id UUID NOT NULL REFERENCES organizations(id),
    policy_sha256 TEXT NOT NULL,
    max_spend_microusd BIGINT NOT NULL CHECK (max_spend_microusd BETWEEN 0 AND 1000000000000),
    max_attempts INTEGER NOT NULL CHECK (max_attempts BETWEEN 0 AND 1000000),
    reserved_microusd BIGINT NOT NULL DEFAULT 0 CHECK (reserved_microusd >= 0 AND reserved_microusd <= max_spend_microusd),
    attempts_reserved INTEGER NOT NULL DEFAULT 0 CHECK (attempts_reserved >= 0 AND attempts_reserved <= max_attempts),
    revoked_at TIMESTAMPTZ
);
CREATE TABLE IF NOT EXISTS model_provider_attempts (
    id UUID PRIMARY KEY,
    run_id UUID NOT NULL REFERENCES model_attempt_authorities(run_id),
    provider TEXT NOT NULL,
    model TEXT NOT NULL,
    reserved_microusd BIGINT NOT NULL CHECK (reserved_microusd > 0),
    outcome TEXT NOT NULL DEFAULT 'reserved' CHECK (outcome IN ('reserved','succeeded','unknown')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    recorded_at TIMESTAMPTZ
);
CREATE INDEX IF NOT EXISTS idx_model_provider_attempts_run ON model_provider_attempts(run_id);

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

-- Non-executable factory preparation receipts
CREATE TABLE IF NOT EXISTS factory_execution_preparations (
    id UUID PRIMARY KEY,
    draft_id UUID NOT NULL UNIQUE REFERENCES factory_specification_drafts(id),
    approval_id UUID NOT NULL REFERENCES factory_specification_reviews(id),
    actor_id UUID NOT NULL REFERENCES users(id),
    preview_sha256 TEXT NOT NULL,
    preview_payload TEXT NOT NULL,
    max_spend_microusd BIGINT NOT NULL DEFAULT 0 CHECK (max_spend_microusd = 0),
    created_at TEXT NOT NULL
);

-- Factory planning lease fence (no external effect grant)
ALTER TABLE work_items ADD COLUMN factory_preparation_id UUID REFERENCES factory_execution_preparations(id);
ALTER TABLE work_items ADD COLUMN claim_generation BIGINT NOT NULL DEFAULT 0 CHECK (claim_generation >= 0);
CREATE INDEX idx_work_items_factory_preparation ON work_items(factory_preparation_id);

-- Local deterministic fixture only; no external grants
CREATE TABLE IF NOT EXISTS factory_synthetic_effects (
    effect_id TEXT PRIMARY KEY,
    work_item_id TEXT NOT NULL REFERENCES work_items(id),
    preparation_id UUID NOT NULL REFERENCES factory_execution_preparations(id),
    claim_generation BIGINT NOT NULL CHECK (claim_generation > 0),
    intent_payload TEXT NOT NULL,
    receipt_payload TEXT NOT NULL,
    max_spend_microusd BIGINT NOT NULL DEFAULT 0 CHECK (max_spend_microusd = 0),
    created_at TEXT NOT NULL
);

-- Signed factory landing evidence
CREATE TABLE IF NOT EXISTS factory_work_landings (
    work_item_id TEXT PRIMARY KEY REFERENCES work_items(id),
    preparation_id UUID NOT NULL REFERENCES factory_execution_preparations(id),
    claim_generation BIGINT NOT NULL CHECK (claim_generation > 0),
    head_sha TEXT NOT NULL,
    statement_payload TEXT NOT NULL,
    receipt_payload TEXT NOT NULL,
    created_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS factory_checkpoint_evidence (
    effect_id TEXT PRIMARY KEY,
    preparation_id UUID NOT NULL REFERENCES factory_execution_preparations(id),
    work_item_id TEXT NOT NULL REFERENCES work_items(id),
    claim_generation BIGINT NOT NULL CHECK (claim_generation > 0),
    receipt_payload TEXT NOT NULL,
    signature_hex TEXT NOT NULL,
    issuer_key_sha256 TEXT NOT NULL,
    created_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS worker_checkpoint_evidence (
    effect_id TEXT PRIMARY KEY,
    run_id UUID NOT NULL REFERENCES agent_runs(id),
    lease_sha256 TEXT NOT NULL,
    receipt_payload TEXT NOT NULL,
    signature_hex TEXT NOT NULL,
    issuer_key_sha256 TEXT NOT NULL,
    created_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS worker_checkpoint_issuers (
    run_id UUID NOT NULL REFERENCES agent_runs(id),
    key_sha256 TEXT NOT NULL CHECK (length(key_sha256) = 64),
    provider TEXT NOT NULL CHECK (length(provider) BETWEEN 1 AND 128),
    key_hex TEXT NOT NULL CHECK (length(key_hex) = 64),
    max_artifact_bytes BIGINT NOT NULL CHECK (max_artifact_bytes BETWEEN 1 AND 4194304),
    valid_until TIMESTAMPTZ NOT NULL,
    revoked_at TIMESTAMPTZ,
    PRIMARY KEY (run_id, key_sha256)
);
CREATE TABLE IF NOT EXISTS worker_checkpoint_admissions (
    effect_id TEXT PRIMARY KEY,
    run_id UUID NOT NULL REFERENCES agent_runs(id),
    lease_sha256 TEXT NOT NULL CHECK (length(lease_sha256) = 64),
    key_sha256 TEXT NOT NULL,
    recipe_payload TEXT NOT NULL CHECK (length(recipe_payload) BETWEEN 1 AND 65536),
    intent_payload TEXT NOT NULL CHECK (length(intent_payload) BETWEEN 1 AND 65536),
    FOREIGN KEY (run_id, key_sha256) REFERENCES worker_checkpoint_issuers(run_id, key_sha256)
);
CREATE TABLE IF NOT EXISTS worker_checkpoint_objects (
    effect_id TEXT PRIMARY KEY REFERENCES worker_checkpoint_admissions(effect_id),
    reference TEXT NOT NULL CHECK (length(reference) BETWEEN 1 AND 1024),
    payload_hex TEXT NOT NULL CHECK (length(payload_hex) <= 8388608)
);

-- Terminal factory planning retirement custody
CREATE TABLE IF NOT EXISTS factory_preparation_retirements (
    id UUID PRIMARY KEY,
    preparation_id UUID NOT NULL UNIQUE REFERENCES factory_execution_preparations(id),
    revocation_id UUID NOT NULL UNIQUE REFERENCES factory_specification_reviews(id),
    actor_id UUID NOT NULL REFERENCES users(id),
    preview_sha256 TEXT NOT NULL,
    created_at TEXT NOT NULL
);
