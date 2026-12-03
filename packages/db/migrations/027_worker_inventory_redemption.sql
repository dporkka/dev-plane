-- +goose Up
-- +goose StatementBegin
CREATE TABLE IF NOT EXISTS worker_inventory_bindings (
    worker_id TEXT PRIMARY KEY REFERENCES worker_lifecycle_state(worker_id),
    primary_uuid TEXT NOT NULL,
    fast_uuid TEXT NOT NULL CHECK (fast_uuid <> primary_uuid),
    cursor_ms BIGINT NOT NULL DEFAULT 0,
    cursor_sequence BIGINT NOT NULL DEFAULT 0,
    observation_generation BIGINT NOT NULL DEFAULT 0,
    observation_ms BIGINT NOT NULL DEFAULT 0,
    primary_free_mib BIGINT NOT NULL DEFAULT 0,
    fast_free_mib BIGINT NOT NULL DEFAULT 0,
    active_claims BIGINT NOT NULL DEFAULT 0,
    maintenance_complete BOOLEAN NOT NULL DEFAULT FALSE
);

CREATE TABLE IF NOT EXISTS worker_dispatch_bindings (
    worker_id TEXT NOT NULL,
    reservation_id TEXT NOT NULL,
    command_sha256 TEXT NOT NULL,
    PRIMARY KEY (worker_id, reservation_id),
    FOREIGN KEY (worker_id, reservation_id) REFERENCES worker_dispatch_reservations(worker_id,reservation_id)
);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
-- Refuse destructive downgrade once enrollment has occurred.
CREATE TABLE worker_redemption_rollback_guard (n BIGINT CHECK (n = 0));
INSERT INTO worker_redemption_rollback_guard SELECT COUNT(*) FROM worker_inventory_bindings;
INSERT INTO worker_redemption_rollback_guard SELECT COUNT(*) FROM worker_dispatch_bindings;
DROP TABLE worker_redemption_rollback_guard;
DROP TABLE IF EXISTS worker_dispatch_bindings;
DROP TABLE IF EXISTS worker_inventory_bindings;
-- +goose StatementEnd
