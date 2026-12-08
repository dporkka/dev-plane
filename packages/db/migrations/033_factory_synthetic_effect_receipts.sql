-- +goose Up
-- +goose StatementBegin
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
-- +goose StatementEnd
-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS factory_synthetic_effects;
-- +goose StatementEnd
