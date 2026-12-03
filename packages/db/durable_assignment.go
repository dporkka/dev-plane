package db

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"
)

func assignmentHash(s []byte) string { h := sha256.Sum256(s); return hex.EncodeToString(h[:]) }
func requireUnmanagedAssignment(ctx context.Context, tx *sql.Tx, worker, reservation string) error {
	var n int
	if e := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM scheduler_dispatch_assignments WHERE worker_id=$1 AND reservation_id=$2", worker, reservation).Scan(&n); e != nil {
		return e
	}
	if n != 0 {
		return errors.New("durable assignment requires fenced authority")
	}
	return nil
}

// IssueDispatchAssignment is controller-only. The trusted caller verifies
// the command/run association and owns the pinned attestor policy. No worker
// request can issue or change this record. Only a hash of the lease is stored.
func (db *DB) IssueDispatchAssignment(ctx context.Context, x TrustedDispatchAssignment) error {
	if e := validateTrustedDispatchAssignment(x, x.WorkerID, x.ReservationID, x.Generation, x.CommandSHA256, time.Now().UTC()); e != nil {
		return e
	}
	raw, e := json.Marshal(x.Receipt)
	if e != nil {
		return e
	}
	return db.WithTx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		w, e := lockWorker(ctx, tx, x.WorkerID)
		if e != nil {
			return e
		}
		now := time.Now().UTC()
		if e = validateTrustedDispatchAssignment(x, x.WorkerID, x.ReservationID, x.Generation, x.CommandSHA256, now); e != nil {
			return e
		}
		if w.Mode != "ready" || w.Generation != x.Generation {
			return errors.New("assignment worker unavailable")
		}
		var n int
		if e = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM worker_dispatch_reservations d JOIN worker_dispatch_bindings b ON b.worker_id=d.worker_id AND b.reservation_id=d.reservation_id WHERE d.worker_id=$1 AND d.reservation_id=$2 AND d.generation=$3 AND d.status='reserved' AND d.not_after_ms>$4 AND b.command_sha256=$5`, x.WorkerID, x.ReservationID, x.Generation, now.UnixMilli(), x.CommandSHA256).Scan(&n); e != nil || n != 1 {
			return errors.New("assignment reservation unavailable")
		}
		if e = db.lockArtifactRunScope(ctx, tx, x.RunID, x.OrganizationID, x.RepositoryID, x.LeaseToken); e != nil {
			return e
		}
		_, e = tx.ExecContext(ctx, `INSERT INTO scheduler_dispatch_assignments(worker_id,reservation_id,generation,command_sha256,run_id,organization_id,repository_id,lease_sha256,ci_repository,ci_pipeline_id,ci_run_id,ci_job_id,ci_attempt_id,receipt_sha256,expires_at_ms,state) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,'issued')`, x.WorkerID, x.ReservationID, x.Generation, x.CommandSHA256, x.RunID, x.OrganizationID, x.RepositoryID, assignmentHash([]byte(x.LeaseToken)), x.Policy.Repository, x.Policy.PipelineID, x.Policy.RunID, x.Policy.JobID, x.Policy.AttemptID, assignmentHash(raw), x.ExpiresAt.UnixMilli())
		return e
	})
}

// RevokeDispatchAssignment cancels only a never-redeemed assignment. A
// consumed assignment is an unresolved intent and requires terminal proof.
func (db *DB) RevokeDispatchAssignment(ctx context.Context, worker, reservation string, generation uint64, digest string) error {
	return db.WithTx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		if _, e := lockWorker(ctx, tx, worker); e != nil {
			return e
		}
		res, e := tx.ExecContext(ctx, "UPDATE scheduler_dispatch_assignments SET state='revoked' WHERE worker_id=$1 AND reservation_id=$2 AND generation=$3 AND command_sha256=$4 AND state='issued'", worker, reservation, generation, digest)
		if e = requireWorkerMutation(res, e); e != nil {
			return e
		}
		res, e = tx.ExecContext(ctx, "UPDATE worker_dispatch_reservations SET status='cancelled' WHERE worker_id=$1 AND reservation_id=$2 AND generation=$3 AND status='reserved'", worker, reservation, generation)
		return requireWorkerMutation(res, e)
	})
}

type DurableAssignmentRedemption struct{ db *DB }

func NewDurableAssignmentRedemption(db *DB) *DurableAssignmentRedemption {
	return &DurableAssignmentRedemption{db: db}
}

var _ WorkerDispatchRedeemer = (*DurableAssignmentRedemption)(nil)

// RedeemBoundDispatch uses the durable assignment itself as resolver. The
// authenticated worker and request supply no tenant or lease authority.
func (a *DurableAssignmentRedemption) RedeemBoundDispatch(ctx context.Context, worker, reservation string, generation uint64, digest string) error {
	deny := errors.New("durable assignment unavailable")
	if a == nil || a.db == nil || worker == "" || reservation == "" || generation == 0 || !commandDigestValid(digest) {
		return deny
	}
	db := a.db
	return db.WithTx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		w, e := lockWorker(ctx, tx, worker)
		if e != nil {
			return e
		}
		var run, org, repo, leaseHash string
		if e = tx.QueryRowContext(ctx, "SELECT run_id,organization_id,repository_id,lease_sha256 FROM scheduler_dispatch_assignments WHERE worker_id=$1 AND reservation_id=$2 AND generation=$3 AND command_sha256=$4 AND state='issued' AND expires_at_ms>$5", worker, reservation, generation, digest, time.Now().UTC().UnixMilli()).Scan(&run, &org, &repo, &leaseHash); e != nil {
			return deny
		}
		var lease string
		if e = tx.QueryRowContext(ctx, "SELECT execution_lease_token FROM agent_runs WHERE id=$1", run).Scan(&lease); e != nil || assignmentHash([]byte(lease)) != leaseHash {
			return deny
		}
		if e = redeemBoundDispatchLocked(ctx, tx, w, reservation, generation, digest); e != nil {
			return e
		}
		if e = db.bindArtifactDispatchRunLocked(ctx, tx, w, reservation, generation, digest, run, org, repo, lease); e != nil {
			return e
		}
		res, e := tx.ExecContext(ctx, "UPDATE scheduler_dispatch_assignments SET state='consumed' WHERE worker_id=$1 AND reservation_id=$2 AND state='issued' AND expires_at_ms>$3", worker, reservation, time.Now().UTC().UnixMilli())
		return requireWorkerMutation(res, e)
	})
}
