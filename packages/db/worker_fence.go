package db

import (
	"context"
	"database/sql"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/ai-dev-control-plane/scheduler"
)

// RegisterWorker begins fail-closed. Only an authenticated operator/control
// plane may invoke lifecycle methods; transport authorization is not implemented here.
func (db *DB) RegisterWorker(ctx context.Context, id string) error {
	if strings.TrimSpace(id) == "" || id != strings.TrimSpace(id) {
		return fmt.Errorf("invalid worker identity")
	}
	_, err := db.ExecContext(ctx, "INSERT INTO worker_lifecycle_state(worker_id,mode,generation) VALUES($1,'recovering',1)", id)
	return err
}

// lockWorker is the common serialization point for every lifecycle change
// and every reservation mutation. UPDATE obtains a PostgreSQL row lock and
// a SQLite writer lock before any snapshot is read.
func lockWorker(ctx context.Context, tx *sql.Tx, id string) (scheduler.WorkerLifecycle, error) {
	w := scheduler.WorkerLifecycle{WorkerID: id}
	res, err := tx.ExecContext(ctx, "UPDATE worker_lifecycle_state SET generation=generation WHERE worker_id=$1", id)
	if err != nil {
		return w, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return w, err
	}
	if n != 1 {
		return w, fmt.Errorf("worker not registered")
	}
	err = tx.QueryRowContext(ctx, "SELECT mode,generation FROM worker_lifecycle_state WHERE worker_id=$1", id).Scan(&w.Mode, &w.Generation)
	return w, err
}

func outstandingWorkerClaims(ctx context.Context, tx *sql.Tx, id string) (count int, primary, fast int64, err error) {
	err = tx.QueryRowContext(ctx, "SELECT COUNT(*),COALESCE(SUM(primary_mib),0),COALESCE(SUM(fast_mib),0) FROM worker_dispatch_reservations WHERE worker_id=$1 AND status IN ('reserved','dispatched')", id).Scan(&count, &primary, &fast)
	return
}

// TransitionWorker uses trusted fresh worker observations, not a caller's
// claim that outstanding dispatches vanished. Reserved and dispatched rows
// survive crashes, expiry, drain and generation changes.
func (db *DB) TransitionWorker(ctx context.Context, id string, next scheduler.WorkerMode, o scheduler.WorkerObservation, p scheduler.WorkerStoragePolicy) error {
	return db.WithTx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		w, err := lockWorker(ctx, tx, id)
		if err != nil {
			return err
		}
		if err := requireLegacyWorker(ctx, tx, id); err != nil {
			return err
		}
		count, _, _, err := outstandingWorkerClaims(ctx, tx, id)
		if err != nil {
			return err
		}
		if o.Active >= 0 && count > o.Active {
			o.Active = count
		}
		updated, err := w.Transition(next, o, p, time.Now().UTC())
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

func (db *DB) ReserveWorkerDispatch(ctx context.Context, id, reservation string, o scheduler.WorkerObservation, p scheduler.WorkerStoragePolicy, primary, fast int64) error {
	if strings.TrimSpace(reservation) == "" {
		return fmt.Errorf("invalid reservation identity")
	}
	return db.WithTx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		w, err := lockWorker(ctx, tx, id)
		if err != nil {
			return err
		}
		if err := requireLegacyWorker(ctx, tx, id); err != nil {
			return err
		}
		_, heldPrimary, heldFast, err := outstandingWorkerClaims(ctx, tx, id)
		if err != nil {
			return err
		}
		// Conservative accounting: subtract all unresolved reservations even
		// if host free-space telemetry already reflects part of their usage.
		if heldPrimary > o.PrimaryFreeMiB || heldFast > o.FastFreeMiB {
			return fmt.Errorf("outstanding reservations exceed observed capacity")
		}
		o.PrimaryFreeMiB -= heldPrimary
		o.FastFreeMiB -= heldFast
		if err = w.Admit(o, p, time.Now().UTC(), primary, fast); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, "INSERT INTO worker_dispatch_reservations(worker_id,reservation_id,generation,primary_mib,fast_mib,not_after_ms,status) VALUES($1,$2,$3,$4,$5,$6,'reserved')", id, reservation, w.Generation, primary, fast, o.ObservedAt.Add(p.MaxAge).UnixMilli())
		return err
	})
}

// StartWorkerDispatch returns success only once. The committed dispatched
// record is an intent fence, NOT proof the external process was launched.
// A crash after commit requires reconciliation; never automatically replay.
func (db *DB) StartWorkerDispatch(ctx context.Context, id, reservation string, generation uint64) error {
	return db.WithTx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		w, err := lockWorker(ctx, tx, id)
		if err != nil {
			return err
		}
		if err := requireLegacyWorker(ctx, tx, id); err != nil {
			return err
		}
		if w.Mode != scheduler.WorkerReady || w.Generation != generation {
			return fmt.Errorf("dispatch generation or mode mismatch")
		}
		res, err := tx.ExecContext(ctx, "UPDATE worker_dispatch_reservations SET status='dispatched' WHERE worker_id=$1 AND reservation_id=$2 AND generation=$3 AND status='reserved' AND not_after_ms>$4", id, reservation, generation, time.Now().UTC().UnixMilli())
		return requireWorkerMutation(res, err)
	})
}

// FinishWorkerDispatch must only be called after authoritative proof:
// completed=true means the dispatched workload is terminal; false cancels
// a never-dispatched reservation. The old generation is retained so a real
// job may finish during drain. Terminal rows are never deleted or reused.
func (db *DB) FinishWorkerDispatch(ctx context.Context, id, reservation string, generation uint64, completed bool) error {
	return db.WithTx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		if _, err := lockWorker(ctx, tx, id); err != nil {
			return err
		}
		if err := requireUnmanagedAssignment(ctx, tx, id, reservation); err != nil {
			return err
		}
		before, after := "reserved", "cancelled"
		if completed {
			before, after = "dispatched", "completed"
		}
		res, err := tx.ExecContext(ctx, "UPDATE worker_dispatch_reservations SET status=$1 WHERE worker_id=$2 AND reservation_id=$3 AND generation=$4 AND status=$5", after, id, reservation, generation, before)
		return requireWorkerMutation(res, err)
	})
}

func requireWorkerMutation(res sql.Result, err error) error {
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return fmt.Errorf("reservation missing, stale, expired or already transitioned")
	}
	return nil
}
