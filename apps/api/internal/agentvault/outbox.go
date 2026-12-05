package agentvault

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"time"

	"github.com/google/uuid"
)

const (
	maxOutboxAttempts = 5
	outboxLease       = 30 * time.Second
)

// Outbox persists the minimal v1 task receipt in the producer transaction.
// Network I/O occurs only after commit; delivery is at-least-once and relies
// on the receiving AgentVault's deterministic external-ID capture contract.
type Outbox struct {
	db          *sql.DB
	client      *Client
	destination string
}

func NewOutbox(db *sql.DB, client *Client) *Outbox {
	if db == nil || client == nil || client.allowedProjectID == "" {
		return nil
	}
	// Destination identity deliberately excludes the token (rotation is safe).
	// Repointing a URL to a different physical vault is an operator-level
	// migration and must not reuse pending receipts without review.
	encoded, _ := json.Marshal([]string{client.baseURL, client.allowedProjectID, client.vaultProject})
	digest := sha256.Sum256(encoded)
	return &Outbox{db: db, client: client, destination: hex.EncodeToString(digest[:])}
}

// AdmitsTask reports whether this existing single-project integration captures
// a task from one of its previously supported ingress paths.
func (o *Outbox) AdmitsTask(projectID, source string) bool {
	if o == nil || projectID != o.client.allowedProjectID {
		return false
	}
	return source == "web" || source == "voice" || source == "dev-plan"
}

// Enqueue must use the transaction that inserts the task.
func (o *Outbox) Enqueue(ctx context.Context, tx *sql.Tx, r TaskCreatedReceipt) error {
	if o == nil || tx == nil {
		return errors.New("agentvault outbox transaction required")
	}
	if err := o.client.validateTaskCreated(r); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO agentvault_outbox
 (task_id,project_id,repository_id,source,created_ns,destination_id)
 VALUES ($1,$2,$3,$4,$5,$6)`, r.TaskID, r.ProjectID, r.RepositoryID, r.Source, r.CreatedAt.UnixNano(), o.destination)
	return err
}

type outboxClaim struct {
	receipt  TaskCreatedReceipt
	attempts int
	token    string
}

func (o *Outbox) claim(ctx context.Context, now time.Time) (*outboxClaim, error) {
	// Exhausted leases are retained as dead letters, not silently discarded.
	_, err := o.db.ExecContext(ctx, `UPDATE agentvault_outbox SET state='dead',lease_token='',lease_until=0
 WHERE destination_id=$1 AND project_id=$2 AND state='pending' AND attempts >= $3 AND lease_until <= $4`,
		o.destination, o.client.allowedProjectID, maxOutboxAttempts, now.Unix())
	if err != nil {
		return nil, err
	}
	var c outboxClaim
	var ns int64
	err = o.db.QueryRowContext(ctx, `SELECT task_id,project_id,repository_id,source,created_ns,attempts
 FROM agentvault_outbox WHERE destination_id=$1 AND project_id=$2 AND state='pending'
 AND next_attempt <= $3 AND lease_until <= $3 AND attempts < $4 ORDER BY next_attempt,task_id LIMIT 1`,
		o.destination, o.client.allowedProjectID, now.Unix(), maxOutboxAttempts).Scan(&c.receipt.TaskID, &c.receipt.ProjectID, &c.receipt.RepositoryID, &c.receipt.Source, &ns, &c.attempts)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	c.receipt.CreatedAt = time.Unix(0, ns).UTC()
	c.token = uuid.NewString()
	result, err := o.db.ExecContext(ctx, `UPDATE agentvault_outbox SET lease_token=$1,lease_until=$2,attempts=attempts+1
 WHERE task_id=$3 AND destination_id=$4 AND project_id=$5 AND state='pending'
 AND attempts=$6 AND next_attempt <= $7 AND lease_until <= $7`,
		c.token, now.Add(outboxLease).Unix(), c.receipt.TaskID, o.destination, o.client.allowedProjectID, c.attempts, now.Unix())
	if err != nil {
		return nil, err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return nil, err
	}
	if n != 1 {
		return nil, nil
	}
	c.attempts++
	return &c, nil
}

func (o *Outbox) finish(ctx context.Context, c *outboxClaim, now time.Time, deliveryErr error) error {
	state := "delivered"
	next := int64(0)
	if deliveryErr != nil {
		state = "pending"
		if c.attempts >= maxOutboxAttempts {
			state = "dead"
		} else {
			next = now.Add(time.Duration(1<<uint(c.attempts-1)) * 5 * time.Second).Unix()
		}
	}
	result, err := o.db.ExecContext(ctx, `UPDATE agentvault_outbox SET state=$1,next_attempt=$2,lease_token='',lease_until=0
 WHERE task_id=$3 AND destination_id=$4 AND project_id=$5 AND state='pending' AND lease_token=$6 AND attempts=$7`,
		state, next, c.receipt.TaskID, o.destination, o.client.allowedProjectID, c.token, c.attempts)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return errors.New("agentvault outbox lease lost")
	}
	return nil
}

// DeliverOne claims and attempts one receipt. Failed delivery is recorded
// durably, with capped exponential backoff and a terminal dead-letter state.
func (o *Outbox) DeliverOne(ctx context.Context, now time.Time) (bool, error) {
	if o == nil {
		return false, nil
	}
	c, err := o.claim(ctx, now)
	if err != nil || c == nil {
		return false, err
	}
	deliveryErr := o.client.LogTaskCreated(ctx, c.receipt)
	if ctx.Err() != nil {
		return true, ctx.Err()
	} // expired lease recovers after restart
	return true, o.finish(ctx, c, now, deliveryErr)
}

// Run is lifecycle-owned by the API process. It neither blocks task requests
// on HTTP delivery nor logs receipt contents, destination URLs, or secrets.
func (o *Outbox) Run(ctx context.Context, logger *slog.Logger) {
	if o == nil {
		return
	}
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if _, err := o.DeliverOne(ctx, time.Now().UTC()); err != nil && ctx.Err() == nil {
				logger.Warn("agentvault outbox delivery or persistence error")
			}
		}
	}
}
