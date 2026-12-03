package db

import (
	"context"
	"fmt"
	"strings"
)

// UnresolvedBoundDispatch is a read-only controller reconciliation record.
// "dispatched" is a committed intent, never evidence that a workload launched.
type UnresolvedBoundDispatch struct {
	WorkerID, ReservationID, Status, CommandSHA256 string
	Generation, CurrentGeneration                  uint64
	PrimaryMiB, FastMiB, NotAfterMS                int64
}

// ListUnresolvedBoundDispatch is controller-only. Caller must authenticate
// and scope the worker independently. The keyset cursor is the last returned
// reservation ID; pages are observations, not a serializable inventory.
// This deliberately includes older generations and expired reservations.
// Absence or expiry is not terminal proof. No mutation or launch occurs.
func (db *DB) ListUnresolvedBoundDispatch(ctx context.Context, worker, after string, limit int) ([]UnresolvedBoundDispatch, error) {
	if worker == "" || strings.TrimSpace(worker) != worker || strings.TrimSpace(after) != after || limit < 1 || limit > 100 {
		return nil, fmt.Errorf("invalid reconciliation scope or page")
	}
	rows, err := db.QueryContext(ctx, `SELECT r.worker_id,r.reservation_id,r.status,b.command_sha256,r.generation,w.generation,r.primary_mib,r.fast_mib,r.not_after_ms
 FROM worker_dispatch_reservations r JOIN worker_dispatch_bindings b ON b.worker_id=r.worker_id AND b.reservation_id=r.reservation_id
 JOIN worker_lifecycle_state w ON w.worker_id=r.worker_id
 WHERE r.worker_id=$1 AND r.reservation_id>$2 AND r.status IN ('reserved','dispatched')
 ORDER BY r.reservation_id LIMIT $3`, worker, after, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]UnresolvedBoundDispatch, 0, limit)
	for rows.Next() {
		var r UnresolvedBoundDispatch
		if err = rows.Scan(&r.WorkerID, &r.ReservationID, &r.Status, &r.CommandSHA256, &r.Generation, &r.CurrentGeneration, &r.PrimaryMiB, &r.FastMiB, &r.NotAfterMS); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}
