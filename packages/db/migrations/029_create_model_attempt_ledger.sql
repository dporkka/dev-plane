-- +goose Up
-- +goose StatementBegin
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
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS model_provider_attempts;
DROP TABLE IF EXISTS model_attempt_authorities;
-- +goose StatementEnd
