package handlers

import (
	"context"
	"database/sql"
	"time"

	"github.com/lib/pq"
	"github.com/mattn/go-sqlite3"
)

type leaseQuery interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

// withLockedLeaseClock samples the database clock only after obtaining the
// existing run-row lock. No new lease or epoch authority is introduced.
func (m *RunLeaseManager) withLockedLeaseClock(ctx context.Context, runID string, apply func(context.Context, *sql.Tx, time.Time) error) error {
	if m == nil || m.db == nil || runID == "" {
		return ErrRunLeaseUnavailable
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	tx, err := m.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	switch m.db.Driver().(type) {
	case *pq.Driver:
		var id string
		if err = tx.QueryRowContext(ctx, "SELECT id FROM agent_runs WHERE id=$1 FOR UPDATE", runID).Scan(&id); err != nil {
			if err == sql.ErrNoRows {
				return ErrRunLeaseUnavailable
			}
			return err
		}
	case *sqlite3.SQLiteDriver:
		// SQLite serializes writers; acquire that lock before sampling time.
		result, e := tx.ExecContext(ctx, "UPDATE agent_runs SET execution_lease_token=execution_lease_token WHERE id=$1", runID)
		if e != nil {
			return e
		}
		n, e := result.RowsAffected()
		if e != nil {
			return e
		}
		if n != 1 {
			return ErrRunLeaseUnavailable
		}
	default:
		return ErrRunLeaseUnavailable
	}
	now, err := m.checkpointDatabaseNow(ctx, tx)
	if err != nil {
		return err
	}
	if err = apply(ctx, tx, now); err != nil {
		return err
	}
	// Read back the actual stored timestamp: PostgreSQL TIMESTAMPTZ may
	// round the Go nanosecond deadline to its own precision.
	var storedExpiry sql.NullTime
	if err = tx.QueryRowContext(ctx, "SELECT execution_lease_expires_at FROM agent_runs WHERE id=$1", runID).Scan(&storedExpiry); err != nil {
		return err
	}
	current, err := m.checkpointDatabaseNow(ctx, tx)
	if err != nil {
		return err
	}
	if !storedExpiry.Valid || !storedExpiry.Time.After(current) {
		return ErrRunLeaseUnavailable
	}
	return tx.Commit()
}

func (m *RunLeaseManager) Acquire(ctx context.Context, runID, token string, ttl time.Duration) error {
	if token == "" || ttl <= 0 {
		return ErrRunLeaseUnavailable
	}
	return m.withLockedLeaseClock(ctx, runID, func(ctx context.Context, tx *sql.Tx, now time.Time) error {
		return m.acquireAt(ctx, tx, runID, token, now, ttl)
	})
}

func (m *RunLeaseManager) Renew(ctx context.Context, runID, token string, ttl time.Duration) error {
	if token == "" || ttl <= 0 {
		return ErrRunLeaseUnavailable
	}
	return m.withLockedLeaseClock(ctx, runID, func(ctx context.Context, tx *sql.Tx, now time.Time) error {
		return m.renewAt(ctx, tx, runID, token, now, ttl)
	})
}

// FlagExpired uses a database-clock snapshot; a contended row is still
// rechecked by the existing status/expiry predicates. It only marks review.
func (m *RunLeaseManager) FlagExpired(ctx context.Context, limit int) ([]string, error) {
	if m == nil || m.db == nil || limit <= 0 || limit > 100 {
		return nil, ErrRunLeaseUnavailable
	}
	tx, err := m.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	// The sweep is not a lease acquisition; no lock or ownership is minted.
	now, err := m.checkpointDatabaseNow(ctx, tx)
	if err != nil {
		return nil, err
	}
	ids, err := m.flagExpiredAt(ctx, tx, now, limit)
	if err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return ids, nil
}
