-- +goose Up
-- +goose StatementBegin
CREATE TABLE IF NOT EXISTS factory_work_landings (
    work_item_id TEXT PRIMARY KEY REFERENCES work_items(id),
    preparation_id UUID NOT NULL REFERENCES factory_execution_preparations(id),
    claim_generation BIGINT NOT NULL CHECK (claim_generation > 0),
    head_sha TEXT NOT NULL,
    statement_payload TEXT NOT NULL,
    receipt_payload TEXT NOT NULL,
    created_at TEXT NOT NULL
);
-- +goose StatementEnd
-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS factory_work_landings;
-- +goose StatementEnd
