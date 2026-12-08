-- +goose Up
-- +goose StatementBegin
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
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS factory_execution_preparations;
-- +goose StatementEnd
