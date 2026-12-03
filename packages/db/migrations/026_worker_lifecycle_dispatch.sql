-- +goose Up
-- +goose StatementBegin
CREATE TABLE IF NOT EXISTS worker_lifecycle_state (
    worker_id TEXT PRIMARY KEY,
    mode TEXT NOT NULL CHECK (mode IN ('ready','draining','maintenance','recovering')),
    generation BIGINT NOT NULL CHECK (generation > 0)
);

CREATE TABLE IF NOT EXISTS worker_dispatch_reservations (
    worker_id TEXT NOT NULL REFERENCES worker_lifecycle_state(worker_id),
    reservation_id TEXT NOT NULL,
    generation BIGINT NOT NULL CHECK (generation > 0),
    primary_mib BIGINT NOT NULL CHECK (primary_mib >= 0),
    fast_mib BIGINT NOT NULL CHECK (fast_mib >= 0),
    not_after_ms BIGINT NOT NULL,
    status TEXT NOT NULL CHECK (status IN ('reserved','dispatched','completed','cancelled')),
    PRIMARY KEY (worker_id, reservation_id)
);

CREATE INDEX IF NOT EXISTS idx_worker_dispatch_outstanding ON worker_dispatch_reservations(worker_id, status);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP INDEX IF EXISTS idx_worker_dispatch_outstanding;
DROP TABLE IF EXISTS worker_dispatch_reservations;
DROP TABLE IF EXISTS worker_lifecycle_state;
-- +goose StatementEnd
