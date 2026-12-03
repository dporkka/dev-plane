-- +goose Up
-- +goose StatementBegin
-- Only the trusted controller writes this fixed resource artifact identity.
-- Existing terminal attempts remain valid, but carry no Rust resource proof.
ALTER TABLE ci_execution_attempts ADD COLUMN rust_artifact_sha256 TEXT
 CHECK (rust_artifact_sha256 IS NULL OR LENGTH(rust_artifact_sha256)=64);
ALTER TABLE ci_execution_attempts ADD COLUMN rust_artifact_bytes BIGINT
 CHECK (
 (rust_artifact_sha256 IS NULL AND rust_artifact_bytes IS NULL)
 OR (rust_artifact_sha256 IS NOT NULL AND rust_artifact_bytes IS NOT NULL
 AND rust_artifact_bytes BETWEEN 1 AND 1048576 AND state='terminal' AND exit_code=0)
 );
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
-- Acquire the transactional schema lock before checking for durable evidence.
-- Preserve migration 033's nonempty-ledger rollback restriction.
ALTER TABLE ci_execution_attempts RENAME TO ci_execution_artifact_rollback_guarded;
CREATE TABLE ci_execution_artifact_rollback_guard (allowed INTEGER NOT NULL CHECK (allowed=1));
INSERT INTO ci_execution_artifact_rollback_guard SELECT CASE WHEN EXISTS
 (SELECT 1 FROM ci_execution_artifact_rollback_guarded ) THEN 0 ELSE 1 END;
DROP TABLE ci_execution_artifact_rollback_guard;
ALTER TABLE ci_execution_artifact_rollback_guarded RENAME TO ci_execution_attempts;
ALTER TABLE ci_execution_attempts DROP COLUMN rust_artifact_bytes;
ALTER TABLE ci_execution_attempts DROP COLUMN rust_artifact_sha256;
-- +goose StatementEnd
