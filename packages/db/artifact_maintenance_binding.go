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

// These controller-only registry operations consume existing durable dispatch
// ownership. They neither authenticate a caller nor authorize physical deletion.
// The future host adapter must hold its allocator fence and verify physical
// identity, qualification and removal receipts. No public worker endpoint.
type boundArtifactRun struct {
	run, org, repo, leaseDigest, status string
	generation                          uint64
}

func loadArtifactDispatch(ctx context.Context, tx *sql.Tx, worker, reservation string) (boundArtifactRun, error) {
	var b boundArtifactRun
	e := tx.QueryRowContext(ctx, `SELECT a.run_id,a.organization_id,a.repository_id,a.lease_sha256,a.generation,d.status FROM artifact_dispatch_runs a JOIN worker_dispatch_reservations d ON d.worker_id=a.worker_id AND d.reservation_id=a.reservation_id AND d.generation=a.generation JOIN worker_dispatch_bindings b ON b.worker_id=a.worker_id AND b.reservation_id=a.reservation_id AND b.command_sha256=a.command_sha256 JOIN scheduler_dispatch_assignments x ON x.worker_id=a.worker_id AND x.reservation_id=a.reservation_id AND x.generation=a.generation AND x.command_sha256=a.command_sha256 AND x.run_id=a.run_id AND x.organization_id=a.organization_id AND x.repository_id=a.repository_id AND x.lease_sha256=a.lease_sha256 AND x.state='consumed' WHERE a.worker_id=$1 AND a.reservation_id=$2`, worker, reservation).Scan(&b.run, &b.org, &b.repo, &b.leaseDigest, &b.generation, &b.status)
	return b, e
}
func artifactLeaseDigest(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}
func validArtifactIdentity(s string) bool {
	return s != "" && strings.TrimSpace(s) == s && len(s) <= 256
}
func (db *DB) lockArtifactRun(ctx context.Context, tx *sql.Tx, b boundArtifactRun, lease, status string) error {
	query := `UPDATE agent_runs SET execution_lease_token=execution_lease_token WHERE id=$1 AND recovery_review_required_at IS NULL`
	args := []any{b.run}
	if lease != "" {
		if artifactLeaseDigest(lease) != b.leaseDigest {
			return fmt.Errorf("origin lease mismatch")
		}
		query += " AND execution_lease_token=$2 AND execution_lease_expires_at>$3"
		args = append(args, lease, time.Now().UTC())
	} else {
		query += " AND execution_lease_token IS NULL AND execution_lease_expires_at IS NULL"
	}
	switch status {
	case "active":
		query += " AND status IN ('admitting','running')"
	case "completed":
		query += " AND status='completed'"
	default:
		return fmt.Errorf("invalid artifact run status")
	}
	res, e := tx.ExecContext(ctx, query, args...)
	if e = requireWorkerMutation(res, e); e != nil {
		return e
	}
	scope := `SELECT t.id FROM agent_runs ar JOIN tasks t ON t.id=ar.task_id JOIN projects p ON p.id=t.project_id JOIN repositories r ON r.id=t.repository_id AND r.project_id=p.id JOIN organizations o ON o.id=p.organization_id WHERE ar.id=$1 AND o.id=$2 AND r.id=$3 AND t.deleted_at IS NULL AND p.deleted_at IS NULL AND r.deleted_at IS NULL AND o.deleted_at IS NULL`
	if db.Driver == "postgres" {
		scope += " FOR SHARE OF t,p,r,o"
	}
	var task string
	return tx.QueryRowContext(ctx, scope, b.run, b.org, b.repo).Scan(&task)
}
func (db *DB) RegisterBoundCIArtifact(ctx context.Context, worker, reservation string, g uint64, resource, lease string) error {
	if !validArtifactIdentity(resource) || lease == "" || g == 0 || g > math.MaxInt64 {
		return fmt.Errorf("invalid artifact registration")
	}
	return db.WithTx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		w, e := lockWorker(ctx, tx, worker)
		if e != nil {
			return e
		}
		if w.Mode != scheduler.WorkerReady || w.Generation != g {
			return fmt.Errorf("worker not ready at origin generation")
		}
		b, e := loadArtifactDispatch(ctx, tx, worker, reservation)
		if e != nil {
			return e
		}
		if b.generation != g || b.status != "dispatched" {
			return fmt.Errorf("bound dispatch required")
		}
		if e = db.lockArtifactRun(ctx, tx, b, lease, "active"); e != nil {
			return e
		}
		_, e = tx.ExecContext(ctx, `INSERT INTO artifact_ci_resources(worker_id,resource_id,reservation_id,state) VALUES($1,$2,$3,'registered')`, worker, resource, reservation)
		return e
	})
}
func (db *DB) QualifyBoundCIArtifact(ctx context.Context, worker, reservation string, g uint64, resource, lease, evidence string) error {
	if !commandDigestValid(evidence) || lease == "" || !validArtifactIdentity(resource) {
		return fmt.Errorf("invalid qualification")
	}
	return db.WithTx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		w, e := lockWorker(ctx, tx, worker)
		if e != nil {
			return e
		}
		if w.Mode != scheduler.WorkerReady && w.Mode != scheduler.WorkerDraining {
			return fmt.Errorf("worker cannot qualify")
		}
		b, e := loadArtifactDispatch(ctx, tx, worker, reservation)
		if e != nil {
			return e
		}
		if b.generation != g || b.status != "dispatched" {
			return fmt.Errorf("origin dispatch mismatch")
		}
		if e = db.lockArtifactRun(ctx, tx, b, lease, "completed"); e != nil {
			return e
		}
		res, e := tx.ExecContext(ctx, `UPDATE artifact_ci_resources SET state='qualified',evidence_sha256=$1 WHERE worker_id=$2 AND resource_id=$3 AND reservation_id=$4 AND state='registered'`, evidence, worker, resource, reservation)
		return requireWorkerMutation(res, e)
	})
}

// ClaimBoundCIArtifact records a durable exclusive candidate, not permission to
// remove a resource. Origin generation comes from the immutable dispatch
// binding; maintenance authority uses the current canonical worker generation.
func (db *DB) ClaimBoundCIArtifact(ctx context.Context, worker string, g uint64, resource, token, evidence string) error {
	if !validArtifactIdentity(resource) || !validArtifactIdentity(token) || !commandDigestValid(evidence) || g == 0 || g > math.MaxInt64 {
		return fmt.Errorf("invalid artifact claim")
	}
	return db.WithTx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		w, e := lockWorker(ctx, tx, worker)
		if e != nil {
			return e
		}
		if w.Mode != scheduler.WorkerMaintenance || w.Generation != g {
			return fmt.Errorf("maintenance generation mismatch")
		}
		n, _, _, e := outstandingWorkerClaims(ctx, tx, worker)
		if e != nil {
			return e
		}
		if n != 0 {
			return fmt.Errorf("outstanding dispatches")
		}
		var reservation string
		if e = tx.QueryRowContext(ctx, `SELECT reservation_id FROM artifact_ci_resources WHERE worker_id=$1 AND resource_id=$2 AND state='qualified' AND evidence_sha256=$3`, worker, resource, evidence).Scan(&reservation); e != nil {
			return e
		}
		b, e := loadArtifactDispatch(ctx, tx, worker, reservation)
		if e != nil {
			return e
		}
		if b.status != "completed" {
			return fmt.Errorf("terminal dispatch required")
		}
		var terminal int
		if e = tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM scheduler_terminal_receipts t JOIN scheduler_host_quiescence_receipts h ON h.worker_id=t.worker_id AND h.reservation_id=t.reservation_id WHERE t.worker_id=$1 AND t.reservation_id=$2", worker, reservation).Scan(&terminal); e != nil || terminal != 1 {
			return fmt.Errorf("durable terminal and host quiescence receipts required")
		}

		if e = db.lockArtifactRun(ctx, tx, b, "", "completed"); e != nil {
			return e
		}
		res, e := tx.ExecContext(ctx, `UPDATE artifact_ci_resources SET state='claimed',maintenance_generation=$1,claim_token=$2 WHERE worker_id=$3 AND resource_id=$4 AND state='qualified' AND evidence_sha256=$5`, g, token, worker, resource, evidence)
		return requireWorkerMutation(res, e)
	})
}

// Unknown physical outcome is durable and cannot be retried. No success
// transition exists until trusted host receipt verification is implemented.
func (db *DB) MarkBoundCIArtifactUncertain(ctx context.Context, worker string, g uint64, resource, token string) error {
	return db.WithTx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		w, e := lockWorker(ctx, tx, worker)
		if e != nil {
			return e
		}
		if w.Mode != scheduler.WorkerMaintenance || w.Generation != g {
			return fmt.Errorf("maintenance generation mismatch")
		}
		res, e := tx.ExecContext(ctx, `UPDATE artifact_ci_resources SET state='uncertain' WHERE worker_id=$1 AND resource_id=$2 AND maintenance_generation=$3 AND claim_token=$4 AND state='claimed'`, worker, resource, g, token)
		return requireWorkerMutation(res, e)
	})
}
func requireNoUnresolvedArtifacts(ctx context.Context, tx *sql.Tx, worker string) error {
	var n int
	if e := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM artifact_ci_resources WHERE worker_id=$1 AND state IN ('claimed','uncertain')`, worker).Scan(&n); e != nil {
		return e
	}
	if n != 0 {
		return fmt.Errorf("unresolved artifact maintenance claims")
	}
	return nil
}
