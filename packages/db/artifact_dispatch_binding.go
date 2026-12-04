package db

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/ai-dev-control-plane/scheduler"
)

// BindArtifactDispatchRun is a trusted-controller-only bridge from an already
// redeemed dispatch to the live execution lease. The authenticated worker
// principal must be obtained through the existing mTLS redemption boundary;
// never call this with arbitrary worker-supplied identity or run/tenant IDs.
// No physical allocation or deletion is authorized by this method alone.
func (db *DB) BindArtifactDispatchRun(ctx context.Context, worker, reservation string, generation uint64, digest, run, organization, repository, lease string) error {
	if strings.TrimSpace(worker) == "" || strings.TrimSpace(reservation) == "" || generation == 0 || generation > math.MaxInt64 || !commandDigestValid(digest) || run == "" || organization == "" || repository == "" || lease == "" {
		return fmt.Errorf("invalid artifact dispatch binding")
	}
	return db.WithTx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		w, e := lockWorker(ctx, tx, worker)
		if e != nil {
			return e
		}
		return db.bindArtifactDispatchRunLocked(ctx, tx, w, reservation, generation, digest, run, organization, repository, lease)
	})
}

func (db *DB) bindArtifactDispatchRunLocked(ctx context.Context, tx *sql.Tx, w scheduler.WorkerLifecycle, reservation string, generation uint64, digest, run, organization, repository, lease string) error {
	worker := w.WorkerID
	if w.Mode != "ready" || w.Generation != generation {
		return fmt.Errorf("artifact dispatch worker generation or mode mismatch")
	}
	var exists int
	if e := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM worker_dispatch_reservations d JOIN worker_dispatch_bindings b ON b.worker_id=d.worker_id AND b.reservation_id=d.reservation_id JOIN worker_inventory_bindings i ON i.worker_id=d.worker_id WHERE d.worker_id=$1 AND d.reservation_id=$2 AND d.generation=$3 AND d.status='dispatched' AND b.command_sha256=$4`, worker, reservation, generation, digest).Scan(&exists); e != nil {
		return e
	}
	if exists != 1 {
		return fmt.Errorf("redeemed bound dispatch required")
	}
	if e := db.lockArtifactRunScope(ctx, tx, run, organization, repository, lease); e != nil {
		return e
	}
	hashed := sha256.Sum256([]byte(lease))
	_, e := tx.ExecContext(ctx, `INSERT INTO artifact_dispatch_runs(worker_id,reservation_id,generation,command_sha256,run_id,organization_id,repository_id,lease_sha256) VALUES($1,$2,$3,$4,$5,$6,$7,$8)`, worker, reservation, generation, digest, run, organization, repository, hex.EncodeToString(hashed[:]))
	return e
}

// RedeemAndBindArtifactDispatchRun atomically redeems a dispatch and binds its
// artifact ownership. The trusted controller must already verify the exact
// command-to-run association and authenticated principal. This is not a public
// endpoint or authority to infer a run from worker-provided data.
func (db *DB) RedeemAndBindArtifactDispatchRun(ctx context.Context, worker, reservation string, generation uint64, digest, run, organization, repository, lease string) error {
	if strings.TrimSpace(worker) == "" || strings.TrimSpace(reservation) == "" || generation == 0 || generation > math.MaxInt64 || !commandDigestValid(digest) || run == "" || organization == "" || repository == "" || lease == "" {
		return fmt.Errorf("invalid atomic dispatch ownership binding")
	}
	return db.WithTx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		w, e := lockWorker(ctx, tx, worker)
		if e != nil {
			return e
		}
		if e = requireUnmanagedAssignment(ctx, tx, worker, reservation); e != nil {
			return e
		}
		if e = redeemBoundDispatchLocked(ctx, tx, w, reservation, generation, digest); e != nil {
			return e
		}
		return db.bindArtifactDispatchRunLocked(ctx, tx, w, reservation, generation, digest, run, organization, repository, lease)
	})
}

func (db *DB) lockArtifactRunScope(ctx context.Context, tx *sql.Tx, run, organization, repository, lease string) error {
	// Lock the run after the canonical worker row, before reading tenant scope.
	// UPDATE obtains a write lock on both supported engines.
	res, e := tx.ExecContext(ctx, `UPDATE agent_runs SET execution_lease_token=execution_lease_token WHERE id=$1 AND status IN ('admitting','running') AND execution_lease_token=$2 AND execution_lease_expires_at>$3 AND recovery_review_required_at IS NULL`, run, lease, time.Now().UTC())
	if e != nil {
		return e
	}
	n, e := res.RowsAffected()
	if e != nil {
		return e
	}
	if n != 1 {
		return fmt.Errorf("live execution lease required")
	}
	return db.lockDispatchTenantScope(ctx, tx, run, organization, repository)
}

// WithScopedDispatchLocks returns an opt-in controller wrapper with no
// fallback to direct scope-table row locking. The trusted operator must
// install and independently audit the pinned SQL function and its owner.
func (db *DB) WithScopedDispatchLocks() (*DB, error) {
	if db == nil || db.Driver != "postgres" {
		return nil, fmt.Errorf("scoped dispatch locks require PostgreSQL")
	}
	copy := *db
	copy.scopedDispatchLocks = true
	return &copy, nil
}

func (db *DB) lockDispatchTenantScope(ctx context.Context, tx *sql.Tx, run, organization, repository string) error {
	if db.scopedDispatchLocks {
		var ok bool
		if e := tx.QueryRowContext(ctx, "SELECT public.lock_dispatch_tenant_scope($1::uuid,$2::uuid,$3::uuid)", run, organization, repository).Scan(&ok); e != nil {
			return e
		}
		if !ok {
			return fmt.Errorf("artifact run scope denied")
		}
		return nil
	}
	query := `SELECT t.id FROM agent_runs ar JOIN tasks t ON t.id=ar.task_id JOIN projects p ON p.id=t.project_id JOIN repositories r ON r.id=t.repository_id AND r.project_id=p.id JOIN organizations o ON o.id=p.organization_id WHERE ar.id=$1 AND o.id=$2 AND r.id=$3 AND t.deleted_at IS NULL AND p.deleted_at IS NULL AND r.deleted_at IS NULL AND o.deleted_at IS NULL`
	if db.Driver == "postgres" {
		query += " FOR SHARE OF t,p,r,o"
	}
	var task string
	if e := tx.QueryRowContext(ctx, query, run, organization, repository).Scan(&task); e != nil {
		return fmt.Errorf("artifact run scope: %w", e)
	}
	return nil
}
