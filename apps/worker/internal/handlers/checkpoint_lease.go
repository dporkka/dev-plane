package handlers

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"

	"github.com/ai-dev-control-plane/execution"
	"github.com/ai-dev-control-plane/execution/buildrecipe"
	"github.com/lib/pq"
	"github.com/mattn/go-sqlite3"
)

const workerCheckpointMaxArtifact = 4 << 20
const workerCheckpointMaxReceipt = 64 << 10

type workerCheckpointScope struct{ RunID, LeaseSHA256, EffectID string }
type workerCheckpointTrust struct {
	Recipe       buildrecipe.Recipe
	Activation   execution.Activation
	Intent       execution.EffectIntent
	Policy       buildrecipe.ReceiptIssuerPolicy
	Custody      buildrecipe.CheckpointCustody
	checkCurrent func(context.Context) error
}

// The server-owned resolver must read the exact pre-admitted activation and
// intent bound to this lease, plus the current issuer and immutable custody
// from transaction-consistent trusted storage. No network calls or dispatch.
// No production resolver or invocation is wired by this candidate.
type workerCheckpointResolver func(context.Context, *sql.Tx, workerCheckpointScope) (workerCheckpointTrust, error)

// recordWorkerCheckpoint records evidence only for the actual run lease.
// It neither acquires authority nor authorizes retries after lease expiry.
func (m *RunLeaseManager) recordWorkerCheckpoint(ctx context.Context, run, token string, r buildrecipe.CheckpointReceipt, sig []byte, resolve workerCheckpointResolver) (bool, error) {
	return m.recordWorkerCheckpointWithLock(ctx, run, token, r, sig, resolve, lockWorkerCheckpointRun)
}

type workerCheckpointRunLock func(context.Context, *sql.Tx, string, string) (sql.NullTime, error)

func (m *RunLeaseManager) recordWorkerCheckpointWithLock(ctx context.Context, run, token string, r buildrecipe.CheckpointReceipt, sig []byte, resolve workerCheckpointResolver, lock workerCheckpointRunLock) (bool, error) {
	if m == nil || m.db == nil || resolve == nil || lock == nil || run == "" || token == "" || r.Intent.RunID != run || len(sig) != ed25519.SignatureSize || r.ArtifactBytes < 0 || r.ArtifactBytes > workerCheckpointMaxArtifact {
		return false, ErrRunLeaseUnavailable
	}
	raw, err := json.Marshal(r)
	if err != nil {
		return false, err
	}
	if len(raw) > workerCheckpointMaxReceipt {
		return false, ErrRunLeaseUnavailable
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	tx, err := m.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelSerializable})
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback() }()
	expiry, err := lock(ctx, tx, run, token)
	if err != nil {
		return false, err
	}
	current, err := m.checkpointDatabaseNow(ctx, tx)
	if err != nil {
		return false, err
	}
	if !expiry.Valid || !expiry.Time.After(current) {
		return false, ErrRunLeaseUnavailable
	}
	tokenDigest := sha256.Sum256([]byte(token))
	leasePin := hex.EncodeToString(tokenDigest[:])
	trust, err := resolve(ctx, tx, workerCheckpointScope{RunID: run, LeaseSHA256: leasePin, EffectID: string(r.Intent.ID)})
	if err != nil {
		return false, err
	}
	if trust.Activation.RunID != run {
		return false, ErrRunLeaseUnavailable
	}
	if trust.Policy.MaxArtifactBytes > workerCheckpointMaxArtifact {
		trust.Policy.MaxArtifactBytes = workerCheckpointMaxArtifact
	}
	if err = buildrecipe.VerifyCheckpointFromCustody(ctx, trust.Recipe, r, trust.Intent, trust.Activation, trust.Policy, sig, trust.Custody); err != nil {
		return false, err
	}
	current, err = m.checkpointDatabaseNow(ctx, tx)
	if err != nil {
		return false, err
	}
	if !expiry.Time.After(current) {
		return false, ErrRunLeaseUnavailable
	}
	keyHash := sha256.Sum256(trust.Policy.Key)
	keyPin, sigHex := hex.EncodeToString(keyHash[:]), hex.EncodeToString(sig)
	var oldRun, oldLease, oldRaw, oldSig, oldKey string
	err = tx.QueryRowContext(ctx, "SELECT run_id,lease_sha256,receipt_payload,signature_hex,issuer_key_sha256 FROM worker_checkpoint_evidence WHERE effect_id=$1", string(r.Intent.ID)).Scan(&oldRun, &oldLease, &oldRaw, &oldSig, &oldKey)
	replay := err == nil
	if replay {
		if oldRun != run || oldLease != leasePin || oldRaw != string(raw) || oldSig != sigHex || oldKey != keyPin {
			return false, ErrRunLeaseUnavailable
		}
	} else {
		if !errors.Is(err, sql.ErrNoRows) {
			return false, err
		}
		_, err = tx.ExecContext(ctx, "INSERT INTO worker_checkpoint_evidence(effect_id,run_id,lease_sha256,receipt_payload,signature_hex,issuer_key_sha256,created_at) VALUES($1,$2,$3,$4,$5,$6,$7)", string(r.Intent.ID), run, leasePin, string(raw), sigHex, keyPin, current.UTC().Format(time.RFC3339Nano))
		if err != nil {
			return false, err
		}
	}
	// Check the database clock after bounded artifact verification, not the time
	// supplied by the caller before acquiring the row lock.
	if trust.checkCurrent != nil {
		if err = trust.checkCurrent(ctx); err != nil {
			return false, err
		}
	}
	current, err = m.checkpointDatabaseNow(ctx, tx)
	if err != nil {
		return false, err
	}
	if !expiry.Time.After(current) {
		return false, ErrRunLeaseUnavailable
	}
	if err = tx.Commit(); err != nil {
		return false, err
	}
	return replay, nil
}

// checkpointDatabaseNow avoids transaction-start timestamps in PostgreSQL.
// Unknown drivers fail closed; SQLite is the local test/development lane.
func (m *RunLeaseManager) checkpointDatabaseNow(ctx context.Context, tx *sql.Tx) (time.Time, error) {
	switch m.db.Driver().(type) {
	case *pq.Driver:
		var now time.Time
		err := tx.QueryRowContext(ctx, "SELECT clock_timestamp()").Scan(&now)
		return now, err
	case *sqlite3.SQLiteDriver:
		var raw string
		if err := tx.QueryRowContext(ctx, "SELECT strftime('%Y-%m-%dT%H:%M:%fZ','now')").Scan(&raw); err != nil {
			return time.Time{}, err
		}
		return time.Parse(time.RFC3339Nano, raw)
	default:
		return time.Time{}, ErrRunLeaseUnavailable
	}
}

func lockWorkerCheckpointRun(ctx context.Context, tx *sql.Tx, run, token string) (sql.NullTime, error) {
	// Lock the existing run row without changing token, status or heartbeat.
	// PostgreSQL takes a row write lock; SQLite serializes writers.
	result, err := tx.ExecContext(ctx, "UPDATE agent_runs SET execution_lease_token=execution_lease_token WHERE id=$1 AND execution_lease_token=$2 AND status='running' AND recovery_review_required_at IS NULL", run, token)
	if err != nil {
		return sql.NullTime{}, err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return sql.NullTime{}, err
	}
	if n != 1 {
		return sql.NullTime{}, ErrRunLeaseUnavailable
	}
	var expiry sql.NullTime
	if err = tx.QueryRowContext(ctx, "SELECT execution_lease_expires_at FROM agent_runs WHERE id=$1", run).Scan(&expiry); err != nil {
		return sql.NullTime{}, err
	}
	return expiry, nil
}
