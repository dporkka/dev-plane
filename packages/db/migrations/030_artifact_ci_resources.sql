-- +goose Up
-- +goose StatementBegin
CREATE TABLE artifact_ci_resources (
 worker_id TEXT NOT NULL,
 resource_id TEXT NOT NULL,
 reservation_id TEXT NOT NULL,
 state TEXT NOT NULL CHECK(state IN ('registered','qualified','claimed','uncertain')),
 evidence_sha256 TEXT,
 maintenance_generation BIGINT CHECK(maintenance_generation>0),
 claim_token TEXT,
 PRIMARY KEY(worker_id,resource_id),
 FOREIGN KEY(worker_id,reservation_id) REFERENCES artifact_dispatch_runs(worker_id,reservation_id),
 CHECK ((state='registered' AND evidence_sha256 IS NULL) OR (state<>'registered' AND evidence_sha256 IS NOT NULL)),
 CHECK ((state IN ('claimed','uncertain') AND maintenance_generation IS NOT NULL AND claim_token IS NOT NULL) OR (state IN ('registered','qualified') AND maintenance_generation IS NULL AND claim_token IS NULL))
);
CREATE INDEX idx_artifact_ci_resources_worker_state ON artifact_ci_resources(worker_id,state);
-- +goose StatementEnd
-- +goose Down
-- +goose StatementBegin
CREATE TABLE artifact_ci_rollback_guard (n BIGINT CHECK(n=0));
INSERT INTO artifact_ci_rollback_guard SELECT COUNT(*) FROM artifact_ci_resources;
DROP TABLE artifact_ci_rollback_guard;
DROP TABLE artifact_ci_resources;
-- +goose StatementEnd
