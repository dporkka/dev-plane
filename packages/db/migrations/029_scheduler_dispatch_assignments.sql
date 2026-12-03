-- +goose Up
-- +goose StatementBegin
CREATE TABLE scheduler_dispatch_assignments (
 worker_id TEXT NOT NULL,
 reservation_id TEXT NOT NULL,
 generation BIGINT NOT NULL CHECK(generation>0),
 command_sha256 TEXT NOT NULL,
 run_id UUID NOT NULL REFERENCES agent_runs(id),
 organization_id UUID NOT NULL REFERENCES organizations(id),
 repository_id UUID NOT NULL REFERENCES repositories(id),
 lease_sha256 TEXT NOT NULL,
 ci_repository TEXT NOT NULL,
 ci_pipeline_id TEXT NOT NULL,
 ci_run_id TEXT NOT NULL,
 ci_job_id TEXT NOT NULL,
 ci_attempt_id TEXT NOT NULL,
 receipt_sha256 TEXT NOT NULL,
 expires_at_ms BIGINT NOT NULL,
 state TEXT NOT NULL CHECK(state IN ('issued','revoked','consumed')),
 PRIMARY KEY(worker_id,reservation_id),
 UNIQUE(ci_repository,ci_pipeline_id,ci_run_id,ci_job_id,ci_attempt_id),
 FOREIGN KEY(worker_id,reservation_id) REFERENCES worker_dispatch_bindings(worker_id,reservation_id)
);
-- +goose StatementEnd
-- +goose Down
-- +goose StatementBegin
CREATE TABLE scheduler_assignment_rollback_guard(n BIGINT CHECK(n=0));
INSERT INTO scheduler_assignment_rollback_guard SELECT COUNT(*) FROM scheduler_dispatch_assignments;
DROP TABLE scheduler_assignment_rollback_guard;
DROP TABLE scheduler_dispatch_assignments;
-- +goose StatementEnd
