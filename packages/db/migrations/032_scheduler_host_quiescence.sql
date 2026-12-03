-- +goose Up
-- +goose StatementBegin
CREATE TABLE scheduler_host_quiescence_receipts (
 worker_id TEXT NOT NULL,
 reservation_id TEXT NOT NULL,
 receipt_sha256 TEXT NOT NULL UNIQUE,
 receipt_json TEXT NOT NULL,
 host_evidence_sha256 TEXT NOT NULL,
 PRIMARY KEY(worker_id,reservation_id),
 FOREIGN KEY(worker_id,reservation_id) REFERENCES scheduler_terminal_receipts(worker_id,reservation_id)
);
-- +goose StatementEnd
-- +goose Down
-- +goose StatementBegin
CREATE TABLE scheduler_host_quiescence_rollback_guard(n BIGINT CHECK(n=0));
INSERT INTO scheduler_host_quiescence_rollback_guard SELECT COUNT(*) FROM scheduler_host_quiescence_receipts;
DROP TABLE scheduler_host_quiescence_rollback_guard;
DROP TABLE scheduler_host_quiescence_receipts;
-- +goose StatementEnd
