package db

import (
	"context"
	"database/sql"
	"encoding/hex"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/ai-dev-control-plane/scheduler"
)

// Bound worker enrollment and observations are controller-only operations.
// Broker authentication and independent evidence reconciliation must happen
// before invocation. A report is not a source of authorization or policy.
func boundPolicy(recovery bool) scheduler.WorkerStoragePolicy {
	p := scheduler.WorkerStoragePolicy{PrimaryFloorMiB: 20480, FastFloorMiB: 35840, MaxAge: time.Minute}
	if recovery {
		p.FastFloorMiB = 46080
	}
	return p
}

func (db *DB) EnrollWorkerInventory(ctx context.Context, id, primary, fast string) error {
	if strings.TrimSpace(primary) == "" || strings.TrimSpace(fast) == "" || primary == fast {
		return fmt.Errorf("invalid volume enrollment")
	}
	return db.WithTx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		w, err := lockWorker(ctx, tx, id)
		if err != nil {
			return err
		}
		if w.Mode != scheduler.WorkerRecovering {
			return fmt.Errorf("enrollment requires recovering worker")
		}
		count, _, _, err := outstandingWorkerClaims(ctx, tx, id)
		if err != nil {
			return err
		}
		if count != 0 {
			return fmt.Errorf("worker has outstanding claims")
		}
		_, err = tx.ExecContext(ctx, "INSERT INTO worker_inventory_bindings(worker_id,primary_uuid,fast_uuid) VALUES($1,$2,$3)", id, primary, fast)
		return err
	})
}

func requireLegacyWorker(ctx context.Context, tx *sql.Tx, id string) error {
	var n int
	if err := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM worker_inventory_bindings WHERE worker_id=$1", id).Scan(&n); err != nil {
		return err
	}
	if n != 0 {
		return fmt.Errorf("enrolled worker requires bound admission")
	}
	return nil
}

func loadBoundInventory(ctx context.Context, tx *sql.Tx, w scheduler.WorkerLifecycle) (scheduler.WorkerInventoryBinding, scheduler.WorkerObservation, error) {
	b := scheduler.WorkerInventoryBinding{NodeID: w.WorkerID, Generation: w.Generation}
	o := scheduler.WorkerObservation{WorkerID: w.WorkerID}
	var observed int64
	err := tx.QueryRowContext(ctx, `SELECT primary_uuid,fast_uuid,cursor_ms,cursor_sequence,observation_generation,observation_ms,primary_free_mib,fast_free_mib,active_claims,maintenance_complete FROM worker_inventory_bindings WHERE worker_id=$1`, w.WorkerID).Scan(&b.PrimaryUUID, &b.FastUUID, &b.LastObservedAtMS, &b.LastSequence, &o.Generation, &observed, &o.PrimaryFreeMiB, &o.FastFreeMiB, &o.Active, &o.MaintenanceComplete)
	o.ObservedAt = time.UnixMilli(observed).UTC()
	o.InventoryComplete = o.Generation != 0 && observed > 0
	return b, o, err
}

func (db *DB) AcceptBoundInventory(ctx context.Context, principal, subject string, r scheduler.NLCBuildInventory, e scheduler.WorkerInventoryEvidence) error {
	var rejected error
	err := db.WithTx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		w, err := lockWorker(ctx, tx, principal)
		if err != nil {
			return err
		}
		b, _, err := loadBoundInventory(ctx, tx, w)
		if err != nil {
			return err
		}
		if r.NodeID != principal || subject != "nlc.placement.inventory."+principal || r.Sequence > math.MaxInt64 {
			return fmt.Errorf("invalid report identity or cursor")
		}
		if r.ObservedAtMS < b.LastObservedAtMS || (r.ObservedAtMS == b.LastObservedAtMS && r.Sequence <= b.LastSequence) {
			return fmt.Errorf("replayed inventory")
		}
		o, err := scheduler.WorkerObservationFromNLC(principal, subject, r, b, e, time.Now().UTC(), boundPolicy(false).MaxAge)
		if err != nil {
			// A newer authenticated but unsafe report revokes previous positive
			// capacity. Advance sane cursors even when unsafe, so delayed healthy reports cannot revive capacity. Never advance on future telemetry.
			rejected = err
			if r.ObservedAtMS > 0 && r.ObservedAtMS <= time.Now().UTC().UnixMilli() && r.Sequence > 0 {
				_, err = tx.ExecContext(ctx, "UPDATE worker_inventory_bindings SET cursor_ms=$1,cursor_sequence=$2,observation_generation=0,observation_ms=0 WHERE worker_id=$3", r.ObservedAtMS, r.Sequence, principal)
			} else {
				_, err = tx.ExecContext(ctx, "UPDATE worker_inventory_bindings SET observation_generation=0,observation_ms=0 WHERE worker_id=$1", principal)
			}
			return err
		}
		_, err = tx.ExecContext(ctx, `UPDATE worker_inventory_bindings SET cursor_ms=$1,cursor_sequence=$2,observation_generation=$3,observation_ms=$4,primary_free_mib=$5,fast_free_mib=$6,active_claims=$7,maintenance_complete=$8 WHERE worker_id=$9`, r.ObservedAtMS, r.Sequence, o.Generation, o.ObservedAt.UnixMilli(), o.PrimaryFreeMiB, o.FastFreeMiB, o.Active, o.MaintenanceComplete, principal)
		return err
	})
	if err != nil {
		return err
	}
	return rejected
}

// TransitionBoundWorker reads the accepted observation under the same row lock
// as reservations. No worker-supplied mode, storage policy or active count.
func (db *DB) TransitionBoundWorker(ctx context.Context, id string, generation uint64, next scheduler.WorkerMode) error {
	return db.WithTx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		w, err := lockWorker(ctx, tx, id)
		if err != nil {
			return err
		}
		if w.Generation != generation {
			return fmt.Errorf("stale transition generation")
		}
		_, o, err := loadBoundInventory(ctx, tx, w)
		if err != nil {
			return err
		}
		if next == scheduler.WorkerDraining {
			o.WorkerID = id
			o.Generation = w.Generation
		}
		count, _, _, err := outstandingWorkerClaims(ctx, tx, id)
		if err != nil {
			return err
		}
		if count > o.Active {
			o.Active = count
		}
		if err := requireNoUnresolvedArtifacts(ctx, tx, id); err != nil {
			return err
		}
		updated, err := w.Transition(next, o, boundPolicy(next == scheduler.WorkerReady), time.Now().UTC())
		if err != nil {
			return err
		}
		if updated.Generation > math.MaxInt64 {
			return fmt.Errorf("generation exhausted")
		}
		_, err = tx.ExecContext(ctx, "UPDATE worker_lifecycle_state SET mode=$1,generation=$2 WHERE worker_id=$3", updated.Mode, updated.Generation, id)
		return err
	})
}

func commandDigestValid(s string) bool {
	decoded, err := hex.DecodeString(s)
	return err == nil && len(decoded) == 32 && s == strings.ToLower(s)
}

func (db *DB) ReserveBoundDispatch(ctx context.Context, id, reservation string, generation uint64, digest string, primary, fast int64) error {
	if strings.TrimSpace(reservation) == "" || !commandDigestValid(digest) {
		return fmt.Errorf("invalid reservation or command digest")
	}
	return db.WithTx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		w, err := lockWorker(ctx, tx, id)
		if err != nil {
			return err
		}
		if w.Generation != generation {
			return fmt.Errorf("stale reservation generation")
		}
		_, o, err := loadBoundInventory(ctx, tx, w)
		if err != nil {
			return err
		}
		_, heldPrimary, heldFast, err := outstandingWorkerClaims(ctx, tx, id)
		if err != nil {
			return err
		}
		if heldPrimary > o.PrimaryFreeMiB || heldFast > o.FastFreeMiB {
			return fmt.Errorf("outstanding reservations exceed capacity")
		}
		o.PrimaryFreeMiB -= heldPrimary
		o.FastFreeMiB -= heldFast
		p := boundPolicy(false)
		if err = w.Admit(o, p, time.Now().UTC(), primary, fast); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, "INSERT INTO worker_dispatch_reservations(worker_id,reservation_id,generation,primary_mib,fast_mib,not_after_ms,status) VALUES($1,$2,$3,$4,$5,$6,'reserved')", id, reservation, generation, primary, fast, o.ObservedAt.Add(p.MaxAge).UnixMilli())
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, "INSERT INTO worker_dispatch_bindings(worker_id,reservation_id,command_sha256) VALUES($1,$2,$3)", id, reservation, digest)
		return err
	})
}

// RedeemBoundDispatch is called only after authenticating the worker principal.
// A committed intent is not proof of external launch. No automatic retry.
func (db *DB) RedeemBoundDispatch(ctx context.Context, id, reservation string, generation uint64, digest string) error {
	if !commandDigestValid(digest) {
		return fmt.Errorf("invalid command digest")
	}
	return db.WithTx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		w, err := lockWorker(ctx, tx, id)
		if err != nil {
			return err
		}
		if err = requireUnmanagedAssignment(ctx, tx, id, reservation); err != nil {
			return err
		}
		return redeemBoundDispatchLocked(ctx, tx, w, reservation, generation, digest)
	})
}

func redeemBoundDispatchLocked(ctx context.Context, tx *sql.Tx, w scheduler.WorkerLifecycle, reservation string, generation uint64, digest string) error {
	id := w.WorkerID
	if w.Mode != scheduler.WorkerReady || w.Generation != generation {
		return fmt.Errorf("dispatch mode or generation mismatch")
	}
	_, o, err := loadBoundInventory(ctx, tx, w)
	if err != nil {
		return err
	}
	_, primary, fast, err := outstandingWorkerClaims(ctx, tx, id)
	if err != nil {
		return err
	}
	// The outstanding reservation is already counted in these totals.
	if err = w.Admit(o, boundPolicy(false), time.Now().UTC(), primary, fast); err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx, `UPDATE worker_dispatch_reservations SET status='dispatched' WHERE worker_id=$1 AND reservation_id=$2 AND generation=$3 AND status='reserved' AND not_after_ms>$4 AND EXISTS (SELECT 1 FROM worker_dispatch_bindings b WHERE b.worker_id=$1 AND b.reservation_id=$2 AND b.command_sha256=$5)`, id, reservation, generation, time.Now().UTC().UnixMilli(), digest)
	return requireWorkerMutation(res, err)
}
