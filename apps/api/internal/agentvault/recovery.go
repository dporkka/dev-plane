package agentvault

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
)

var ErrRecoveryNotAdmitted = errors.New("agentvault recovery not admitted")

// RecoverDeadLetter requeues one dead receipt at its original destination.
// The caller must supply an authenticated actor identity (not request-body
// identity). The database rechecks current ownership and role and commits the
// audit event and requeue together. HTTP callers must enforce the recovery capability before invoking it.
func (o *Outbox) RecoverDeadLetter(ctx context.Context, taskID, actorID, orgID string, now time.Time) error {
	if o == nil || !canonicalID.MatchString(taskID) || !canonicalID.MatchString(actorID) || !canonicalID.MatchString(orgID) {
		return ErrRecoveryNotAdmitted
	}
	tx, err := o.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.ExecContext(ctx, `UPDATE agentvault_outbox SET state='pending',attempts=0,next_attempt=$1,lease_until=0,lease_token=''
 WHERE task_id=$2 AND destination_id=$3 AND project_id=$4 AND state='dead' AND lease_token=''
 AND EXISTS (
 SELECT 1 FROM tasks t
 JOIN projects p ON p.id=t.project_id
 JOIN repositories r ON r.id=t.repository_id AND r.project_id=p.id
 JOIN users u ON u.organization_id=p.organization_id
 WHERE CAST(t.id AS TEXT)=agentvault_outbox.task_id
 AND CAST(p.id AS TEXT)=agentvault_outbox.project_id
 AND CAST(r.id AS TEXT)=agentvault_outbox.repository_id
 AND t.deleted_at IS NULL AND p.deleted_at IS NULL AND r.deleted_at IS NULL AND u.deleted_at IS NULL
 AND CAST(u.id AS TEXT)=$5 AND CAST(u.organization_id AS TEXT)=$6
 AND u.role IN ('owner','admin')
 )`, now.Unix(), taskID, o.destination, o.client.allowedProjectID, actorID, orgID)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return ErrRecoveryNotAdmitted
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO audit_logs(id,organization_id,actor_type,actor_id,action,resource_type,resource_id,details,created_at)
 VALUES ($1,$2,'user',$3,'agentvault.outbox.recover','task',$4,'{}',$5)`, uuid.NewString(), orgID, actorID, taskID, now.UTC())
	if err != nil {
		return err
	}
	return tx.Commit()
}
