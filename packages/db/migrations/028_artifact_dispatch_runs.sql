-- +goose Up
-- +goose StatementBegin
CREATE TABLE artifact_dispatch_runs (
 worker_id TEXT NOT NULL,
 reservation_id TEXT NOT NULL,
 generation BIGINT NOT NULL CHECK (generation > 0),
 command_sha256 TEXT NOT NULL,
 run_id UUID NOT NULL UNIQUE REFERENCES agent_runs(id),
 organization_id UUID NOT NULL REFERENCES organizations(id),
 repository_id UUID NOT NULL REFERENCES repositories(id),
 lease_sha256 TEXT NOT NULL,
 PRIMARY KEY(worker_id,reservation_id),
 FOREIGN KEY(worker_id,reservation_id) REFERENCES worker_dispatch_bindings(worker_id,reservation_id)
);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
CREATE TABLE artifact_dispatch_rollback_guard (n BIGINT CHECK(n=0));
INSERT INTO artifact_dispatch_rollback_guard SELECT COUNT(*) FROM artifact_dispatch_runs;
DROP TABLE artifact_dispatch_rollback_guard;
DROP TABLE artifact_dispatch_runs;
-- +goose StatementEnd
