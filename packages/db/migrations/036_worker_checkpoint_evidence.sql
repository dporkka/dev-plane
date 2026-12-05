-- +goose Up
-- +goose StatementBegin
CREATE TABLE IF NOT EXISTS worker_checkpoint_evidence (
    effect_id TEXT PRIMARY KEY,
    run_id UUID NOT NULL REFERENCES agent_runs(id),
    lease_sha256 TEXT NOT NULL,
    receipt_payload TEXT NOT NULL,
    signature_hex TEXT NOT NULL,
    issuer_key_sha256 TEXT NOT NULL,
    created_at TEXT NOT NULL
);
-- +goose StatementEnd
-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS worker_checkpoint_evidence;
-- +goose StatementEnd
