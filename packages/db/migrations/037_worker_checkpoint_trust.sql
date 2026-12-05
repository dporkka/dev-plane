-- +goose Up
-- +goose StatementBegin
-- Stored evidence of independent admission, not a new admission authority.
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
-- +goose StatementEnd
-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS worker_checkpoint_objects;
DROP TABLE IF EXISTS worker_checkpoint_admissions;
DROP TABLE IF EXISTS worker_checkpoint_issuers;
-- +goose StatementEnd
