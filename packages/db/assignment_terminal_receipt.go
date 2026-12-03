package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"math"
	"time"

	rp "github.com/ai-dev-control-plane/repoprotocol"
)

// RecordAssignmentTerminalReceipt records a signed provider success against
// the original, immutable assigned observation. The policy is controller
// configuration, not worker input. Neither provider success nor this method
// proves host process termination, releases a reservation, or permits deletion.
// Failed/ambiguous outcomes remain fenced for independent reconciliation.
func (db *DB) RecordAssignmentTerminalReceipt(ctx context.Context, worker, reservation string, generation uint64, digest string, policy rp.RemoteCIPolicy, assigned, terminal rp.RemoteCIReceipt) error {
	deny := fmt.Errorf("terminal assignment evidence unavailable")
	if worker == "" || reservation == "" || generation == 0 || generation > math.MaxInt64 || !commandDigestValid(digest) || policy.Provider != "woodpecker" {
		return deny
	}
	if assigned.VerifyObservation(policy) != nil || terminal.Verify(assigned.Record.HeadSHA, policy) != nil {
		return deny
	}
	a, b := assigned.Record, terminal.Record
	if a.State != rp.CIStateAssigned || a.WorkerID != worker || b.WorkerID != worker ||
		a.PipelineID != policy.PipelineID || a.RunID != policy.RunID || a.JobID != policy.JobID || a.AttemptID != policy.AttemptID ||
		!a.QueuedAt.Equal(b.QueuedAt) || !a.AssignedAt.Equal(b.AssignedAt) || b.FinishedAt.After(time.Now().UTC()) {
		return deny
	}
	original, e := json.Marshal(assigned)
	if e != nil {
		return e
	}
	finished, e := json.Marshal(terminal)
	if e != nil {
		return e
	}
	return db.WithTx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		if _, e := lockWorker(ctx, tx, worker); e != nil {
			return e
		}
		var n int
		e := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM scheduler_dispatch_assignments x JOIN artifact_dispatch_runs a ON a.worker_id=x.worker_id AND a.reservation_id=x.reservation_id AND a.generation=x.generation AND a.command_sha256=x.command_sha256 AND a.run_id=x.run_id AND a.organization_id=x.organization_id AND a.repository_id=x.repository_id AND a.lease_sha256=x.lease_sha256 JOIN worker_dispatch_reservations d ON d.worker_id=x.worker_id AND d.reservation_id=x.reservation_id AND d.generation=x.generation JOIN worker_dispatch_bindings c ON c.worker_id=x.worker_id AND c.reservation_id=x.reservation_id AND c.command_sha256=x.command_sha256 WHERE x.worker_id=$1 AND x.reservation_id=$2 AND x.generation=$3 AND x.command_sha256=$4 AND x.state='consumed' AND d.status='dispatched' AND x.ci_repository=$5 AND x.ci_pipeline_id=$6 AND x.ci_run_id=$7 AND x.ci_job_id=$8 AND x.ci_attempt_id=$9 AND x.receipt_sha256=$10`, worker, reservation, generation, digest, policy.Repository, policy.PipelineID, policy.RunID, policy.JobID, policy.AttemptID, assignmentHash(original)).Scan(&n)
		if e != nil {
			return e
		}
		if n != 1 {
			return deny
		}
		_, e = tx.ExecContext(ctx, `INSERT INTO scheduler_terminal_receipts(worker_id,reservation_id,receipt_sha256,receipt_json,assigned_receipt_json) VALUES($1,$2,$3,$4,$5)`, worker, reservation, assignmentHash(finished), string(finished), string(original))
		return e
	})
}
