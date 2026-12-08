-- +goose Up
-- +goose StatementBegin
ALTER TABLE work_items ADD COLUMN factory_preparation_id UUID REFERENCES factory_execution_preparations(id);
ALTER TABLE work_items ADD COLUMN claim_generation BIGINT NOT NULL DEFAULT 0 CHECK (claim_generation >= 0);
CREATE INDEX idx_work_items_factory_preparation ON work_items(factory_preparation_id);
-- +goose StatementEnd
-- +goose Down
-- +goose StatementBegin
DROP INDEX idx_work_items_factory_preparation;
ALTER TABLE work_items DROP COLUMN claim_generation;
ALTER TABLE work_items DROP COLUMN factory_preparation_id;
-- +goose StatementEnd
