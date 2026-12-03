-- +goose Up
-- +goose StatementBegin
CREATE TABLE scheduler_terminal_receipts (
 worker_id TEXT NOT NULL,
 reservation_id TEXT NOT NULL,
 receipt_sha256 TEXT NOT NULL UNIQUE,
 receipt_json TEXT NOT NULL,
 outcome TEXT NOT NULL CHECK(outcome IN ('passed','tests_failed')),
 finished_at_ms BIGINT NOT NULL,
 recorded_at_ms BIGINT NOT NULL,
 PRIMARY KEY(worker_id,reservation_id),
 FOREIGN KEY(worker_id,reservation_id) REFERENCES scheduler_dispatch_assignments(worker_id,reservation_id)
);
-- +goose StatementEnd
-- +goose Down
-- +goose StatementBegin
CREATE TABLE scheduler_terminal_rollback_guard(n BIGINT CHECK(n=0));
INSERT INTO scheduler_terminal_rollback_guard SELECT COUNT(*) FROM scheduler_terminal_receipts;
DROP TABLE scheduler_terminal_rollback_guard;
DROP TABLE scheduler_terminal_receipts;
-- +goose StatementEnd
