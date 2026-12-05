-- +goose Up
-- +goose StatementBegin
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
-- +goose StatementEnd
-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS factory_checkpoint_evidence;
-- +goose StatementEnd
