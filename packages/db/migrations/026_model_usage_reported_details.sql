-- +goose Up
-- +goose StatementBegin
ALTER TABLE model_usage ADD COLUMN requested_model TEXT;
ALTER TABLE model_usage ADD COLUMN reported_model TEXT;
ALTER TABLE model_usage ADD COLUMN reported_provider TEXT;
ALTER TABLE model_usage ADD COLUMN provider_request_id TEXT;
ALTER TABLE model_usage ADD COLUMN usage_status TEXT NOT NULL DEFAULT 'legacy';
ALTER TABLE model_usage ADD COLUMN reported_input_tokens BIGINT;
ALTER TABLE model_usage ADD COLUMN reported_output_tokens BIGINT;
ALTER TABLE model_usage ADD COLUMN reported_total_tokens BIGINT;
ALTER TABLE model_usage ADD COLUMN cached_input_tokens BIGINT;
ALTER TABLE model_usage ADD COLUMN reasoning_tokens BIGINT;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE model_usage DROP COLUMN reasoning_tokens;
ALTER TABLE model_usage DROP COLUMN cached_input_tokens;
ALTER TABLE model_usage DROP COLUMN reported_total_tokens;
ALTER TABLE model_usage DROP COLUMN reported_output_tokens;
ALTER TABLE model_usage DROP COLUMN reported_input_tokens;
ALTER TABLE model_usage DROP COLUMN usage_status;
ALTER TABLE model_usage DROP COLUMN provider_request_id;
ALTER TABLE model_usage DROP COLUMN reported_provider;
ALTER TABLE model_usage DROP COLUMN reported_model;
ALTER TABLE model_usage DROP COLUMN requested_model;
-- +goose StatementEnd
