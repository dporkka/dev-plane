package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	rp "github.com/ai-dev-control-plane/repoprotocol"
)

// CompleteAssignedDispatch is controller-only. Policy is pinned by trusted
// controller configuration, never accepted from a workload. The issuer must
// attest actual terminal execution, including quiescence of its workload.
// This first pilot accepts only explicit process exits (pass/test failure).
// No inference from cancellation, expiry, missing jobs, or infrastructure errors.
// Completion releases the reservation, not the run, artifact or physical resource.
func (db *DB) CompleteAssignedDispatch(ctx context.Context, worker, reservation string, generation uint64, digest string, policy rp.RemoteCIPolicy, original, terminal rp.RemoteCIReceipt) error {
	return errors.New("independent host quiescence receipt required")
}

// CompleteQuiescentAssignedDispatch verifies separate provider and host
// observations, then persists both and releases capacity atomically.
// Trusted controller policy must be pinned independently of either receipt.
func (db *DB) CompleteQuiescentAssignedDispatch(ctx context.Context, worker, reservation string, generation uint64, digest string, policy rp.RemoteCIPolicy, original, terminal rp.RemoteCIReceipt, hostPolicy HostQuiescencePolicy, host HostQuiescenceReceipt) error {
	deny := errors.New("terminal dispatch evidence unavailable")
	if worker == "" || reservation == "" || generation == 0 || !commandDigestValid(digest) || policy.Provider != "woodpecker" {
		return deny
	}
	if original.VerifyObservation(policy) != nil || terminal.VerifyObservation(policy) != nil {
		return deny
	}
	o, r := original.Record, terminal.Record
	if o.State != rp.CIStateAssigned || r.State != rp.CIStateTerminal || o.WorkerID != worker || r.WorkerID != worker || r.HeadSHA != o.HeadSHA || r.PipelineID != o.PipelineID || r.RunID != o.RunID || r.JobID != o.JobID || r.AttemptID != o.AttemptID || r.PipelineID != policy.PipelineID || r.RunID != policy.RunID || r.JobID != policy.JobID || r.AttemptID != policy.AttemptID || !r.QueuedAt.Equal(o.QueuedAt) || !r.AssignedAt.Equal(o.AssignedAt) || r.StartedAt.IsZero() || r.FinishedAt.After(time.Now().UTC()) || (r.Outcome != rp.CIOutcomePassed && r.Outcome != rp.CIOutcomeTestsFailed) {
		return deny
	}
	raw, e := json.Marshal(original)
	if e != nil {
		return e
	}
	terminalRaw, e := json.Marshal(terminal)
	if e != nil {
		return e
	}
	if e = verifyHostQuiescence(worker, reservation, generation, digest, policy, terminal, hostPolicy, host, time.Now().UTC()); e != nil {
		return e
	}
	hostRaw, e := json.Marshal(host)
	if e != nil {
		return e
	}
	return db.WithTx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		if _, e := lockWorker(ctx, tx, worker); e != nil {
			return e
		}
		if e := verifyHostQuiescence(worker, reservation, generation, digest, policy, terminal, hostPolicy, host, time.Now().UTC()); e != nil {
			return e
		}
		var n int
		if e := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM scheduler_dispatch_assignments a JOIN worker_dispatch_reservations d ON d.worker_id=a.worker_id AND d.reservation_id=a.reservation_id JOIN artifact_dispatch_runs b ON b.worker_id=a.worker_id AND b.reservation_id=a.reservation_id AND b.generation=a.generation AND b.command_sha256=a.command_sha256 AND b.run_id=a.run_id AND b.organization_id=a.organization_id AND b.repository_id=a.repository_id AND b.lease_sha256=a.lease_sha256 WHERE a.worker_id=$1 AND a.reservation_id=$2 AND a.generation=$3 AND a.command_sha256=$4 AND a.state='consumed' AND a.receipt_sha256=$5 AND a.ci_repository=$6 AND a.ci_pipeline_id=$7 AND a.ci_run_id=$8 AND a.ci_job_id=$9 AND a.ci_attempt_id=$10 AND d.status='dispatched' AND d.generation=a.generation`, worker, reservation, generation, digest, assignmentHash(raw), r.Repository, r.PipelineID, r.RunID, r.JobID, r.AttemptID).Scan(&n); e != nil || n != 1 {
			return deny
		}
		if _, e := tx.ExecContext(ctx, "INSERT INTO scheduler_terminal_receipts(worker_id,reservation_id,receipt_sha256,receipt_json,outcome,finished_at_ms,recorded_at_ms) VALUES($1,$2,$3,$4,$5,$6,$7)", worker, reservation, assignmentHash(terminalRaw), string(terminalRaw), r.Outcome, r.FinishedAt.UnixMilli(), time.Now().UTC().UnixMilli()); e != nil {
			return e
		}
		if _, e := tx.ExecContext(ctx, "INSERT INTO scheduler_host_quiescence_receipts(worker_id,reservation_id,receipt_sha256,receipt_json,host_evidence_sha256) VALUES($1,$2,$3,$4,$5)", worker, reservation, assignmentHash(hostRaw), string(hostRaw), host.Record.HostEvidenceSHA256); e != nil {
			return e
		}
		res, e := tx.ExecContext(ctx, "UPDATE worker_dispatch_reservations SET status='completed' WHERE worker_id=$1 AND reservation_id=$2 AND generation=$3 AND status='dispatched'", worker, reservation, generation)
		return requireWorkerMutation(res, e)
	})
}
