package budget

import (
	"context"
	"database/sql"
	"errors"
	"regexp"

	"github.com/google/uuid"
)

var (
	attemptPolicyPin  = regexp.MustCompile(`^[a-f0-9]{64}$`)
	attemptIdentifier = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.:/@-]{0,199}$`)
	ErrAttemptDenied  = errors.New("provider attempt authority unavailable or exhausted")
)

// RunAttemptLedger is bound to a trusted server-selected run and policy digest.
// Construction does not create authority. A separate privileged admission
// transaction must provision the exact aggregate budget; no grant API exists
// here. Existing task budgets and review receipts cannot implicitly grant it.
type RunAttemptLedger struct {
	db                        *sql.DB
	organization, run, policy string
}

func NewRunAttemptLedger(db *sql.DB, organization, run, policy string) *RunAttemptLedger {
	return &RunAttemptLedger{db: db, organization: organization, run: run, policy: policy}
}

func (l *RunAttemptLedger) valid() bool {
	if l == nil || l.db == nil || !attemptPolicyPin.MatchString(l.policy) {
		return false
	}
	_, orgErr := uuid.Parse(l.organization)
	_, runErr := uuid.Parse(l.run)
	return orgErr == nil && runErr == nil
}

// Reserve atomically consumes a positive upper bound and one attempt slot
// before a provider call. A crash, cancellation or uncertain outcome never
// refunds either. SQL serialization errors are terminal to the caller.
func (l *RunAttemptLedger) Reserve(ctx context.Context, provider, model string, maxMicrousd int64) (string, error) {
	if !l.valid() || !attemptIdentifier.MatchString(provider) || !attemptIdentifier.MatchString(model) || maxMicrousd <= 0 || maxMicrousd > 1000000000000 {
		return "", ErrAttemptDenied
	}
	tx, err := l.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelSerializable})
	if err != nil {
		return "", err
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.ExecContext(ctx, `
 UPDATE model_attempt_authorities
 SET reserved_microusd=reserved_microusd+$1, attempts_reserved=attempts_reserved+1
 WHERE run_id=$2 AND organization_id=$3 AND policy_sha256=$4
 AND revoked_at IS NULL AND attempts_reserved<max_attempts
 AND reserved_microusd<=max_spend_microusd-$1
 AND EXISTS (
 SELECT 1 FROM agent_runs ar
 JOIN tasks t ON t.id=ar.task_id
 JOIN projects p ON p.id=t.project_id
 JOIN repositories r ON r.id=t.repository_id AND r.project_id=p.id
 JOIN organizations o ON o.id=p.organization_id
 WHERE ar.id=$2 AND p.organization_id=$3 AND ar.status='running'
 AND t.deleted_at IS NULL AND p.deleted_at IS NULL AND r.deleted_at IS NULL AND o.deleted_at IS NULL
 )
 `, maxMicrousd, l.run, l.organization, l.policy)
	if err != nil {
		return "", err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return "", err
	}
	if n != 1 {
		return "", ErrAttemptDenied
	}
	id := uuid.NewString()
	if _, err = tx.ExecContext(ctx, `
 INSERT INTO model_provider_attempts(id,run_id,provider,model,reserved_microusd) VALUES($1,$2,$3,$4,$5)
 `, id, l.run, provider, model, maxMicrousd); err != nil {
		return "", err
	}
	if err = tx.Commit(); err != nil {
		return "", err
	}
	return id, nil
}

// Record captures the terminal local observation without modifying the
// conservative budget debit. Accounting after revocation remains permitted.
func (l *RunAttemptLedger) Record(ctx context.Context, id, outcome string) error {
	if !l.valid() || (outcome != "succeeded" && outcome != "unknown") {
		return ErrAttemptDenied
	}
	if _, err := uuid.Parse(id); err != nil {
		return ErrAttemptDenied
	}
	res, err := l.db.ExecContext(ctx, `
 UPDATE model_provider_attempts SET outcome=$1,recorded_at=CURRENT_TIMESTAMP
 WHERE id=$2 AND run_id=$3 AND outcome='reserved'
 AND EXISTS(SELECT 1 FROM model_attempt_authorities a WHERE a.run_id=$3 AND a.organization_id=$4 AND a.policy_sha256=$5)
 `, outcome, id, l.run, l.organization, l.policy)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return ErrAttemptDenied
	}
	return nil
}
