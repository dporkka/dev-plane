-- +goose Up
-- +goose StatementBegin
CREATE TABLE IF NOT EXISTS factory_preparation_retirements (
    id UUID PRIMARY KEY,
    preparation_id UUID NOT NULL UNIQUE REFERENCES factory_execution_preparations(id),
    revocation_id UUID NOT NULL UNIQUE REFERENCES factory_specification_reviews(id),
    actor_id UUID NOT NULL REFERENCES users(id),
    preview_sha256 TEXT NOT NULL,
    created_at TEXT NOT NULL
);
-- +goose StatementEnd
-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS factory_preparation_retirements;
-- +goose StatementEnd
