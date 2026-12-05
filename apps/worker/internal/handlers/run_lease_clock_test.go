package handlers

import (
	"context"
	"database/sql"
	"errors"
	"net/url"
	"os"
	"testing"
	"time"
)

func TestRunLeaseUsesDatabaseClock(t *testing.T) {
	db := newRunLeaseTestDB(t)
	m := NewRunLeaseManager(db, nil)
	ctx := context.Background()
	// The public API no longer accepts a caller timestamp.
	if err := m.Acquire(ctx, "queued", "owner", time.Minute); err != nil {
		t.Fatal(err)
	}
	var heartbeat time.Time
	if err := db.QueryRow("SELECT execution_heartbeat_at FROM agent_runs WHERE id='queued'").Scan(&heartbeat); err != nil {
		t.Fatal(err)
	}
	if delta := time.Since(heartbeat); delta < -time.Second || delta > time.Minute {
		t.Fatalf("caller clock leaked into lease: %s", heartbeat)
	}
	if _, err := db.Exec("UPDATE agent_runs SET status='running',execution_lease_expires_at=$1 WHERE id='queued'", time.Now().Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err := m.Renew(ctx, "queued", "owner", time.Minute); !errors.Is(err, ErrRunLeaseUnavailable) {
		t.Fatalf("expired lease renewed with stale caller time: %v", err)
	}
}

func TestRunLeaseDatabaseClockPostgres(t *testing.T) {
	raw := os.Getenv("WORKER_LEASE_CLOCK_TEST_POSTGRES_URL")
	if raw == "" {
		t.Skip("requires disposable PostgreSQL")
	}
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() != "127.0.0.1" || u.Path != "/worker_lease_clock_test" || u.RawQuery != "sslmode=disable" {
		t.Fatal("refusing non-fixture database")
	}
	db, err := sql.Open("postgres", raw)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	db.SetMaxOpenConns(4)
	var name string
	if err = db.QueryRow("SELECT current_database()").Scan(&name); err != nil || name != "worker_lease_clock_test" {
		t.Fatal("wrong database", err)
	}
	if _, err = db.Exec(`CREATE TABLE agent_runs(id TEXT PRIMARY KEY,status TEXT NOT NULL,execution_lease_token TEXT,execution_lease_expires_at TIMESTAMPTZ,execution_heartbeat_at TIMESTAMPTZ,recovery_review_required_at TIMESTAMPTZ); INSERT INTO agent_runs(id,status) VALUES ('run','queued')`); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	m := NewRunLeaseManager(db, nil)
	if err = m.Acquire(ctx, "run", "owner", time.Minute); err != nil {
		t.Fatal(err)
	}
	var clockAge float64
	if err = db.QueryRow("SELECT EXTRACT(EPOCH FROM clock_timestamp()-execution_heartbeat_at) FROM agent_runs WHERE id='run'").Scan(&clockAge); err != nil || clockAge < 0 || clockAge > 5 {
		t.Fatal("acquisition clock", clockAge, err)
	}
	if _, err = db.Exec("UPDATE agent_runs SET status='running',execution_lease_expires_at=clock_timestamp()+interval '1.5 seconds' WHERE id='run'"); err != nil {
		t.Fatal(err)
	}
	var before time.Time
	if err = db.QueryRow("SELECT execution_lease_expires_at FROM agent_runs WHERE id='run'").Scan(&before); err != nil {
		t.Fatal(err)
	}
	blocker, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = blocker.Rollback() }()
	var id string
	if err = blocker.QueryRow("SELECT id FROM agent_runs WHERE id='run' FOR UPDATE").Scan(&id); err != nil {
		t.Fatal(err)
	}
	// A canceled lock wait must neither renew nor mutate the existing lease.
	shortCtx, stop := context.WithTimeout(ctx, 100*time.Millisecond)
	err = m.Renew(shortCtx, "run", "owner", time.Minute)
	stop()
	if err == nil {
		t.Fatal("timed-out lock wait renewed the lease")
	}
	result := make(chan error, 1)
	go func() { result <- m.Renew(ctx, "run", "owner", time.Minute) }()
	// Observe the actual waiting row lock rather than assuming the goroutine ran.
	deadline := time.Now().Add(time.Second)
	for {
		var waiting bool
		if err = db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM pg_stat_activity WHERE datname=current_database() AND pid<>pg_backend_pid() AND wait_event_type='Lock' AND query LIKE 'SELECT id FROM agent_runs WHERE id=%')`).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
		if waiting {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("renewal did not wait on row lock")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if _, err = blocker.ExecContext(ctx, "SELECT pg_sleep(1.8)"); err != nil {
		t.Fatal(err)
	}
	if err = blocker.Commit(); err != nil {
		t.Fatal(err)
	}
	if err = <-result; !errors.Is(err, ErrRunLeaseUnavailable) {
		t.Fatalf("expired renewal accepted: %v", err)
	}
	var after time.Time
	if err = db.QueryRow("SELECT execution_lease_expires_at FROM agent_runs WHERE id='run'").Scan(&after); err != nil || !after.Equal(before) {
		t.Fatal("expired lease mutated", after, err)
	}
	ids, err := m.FlagExpired(ctx, 10)
	if err != nil || len(ids) != 1 || ids[0] != "run" {
		t.Fatal("database-clock sweep", ids, err)
	}
	if err = m.Renew(ctx, "run", "owner", time.Minute); !errors.Is(err, ErrRunLeaseUnavailable) {
		t.Fatal("review-marked lease renewed", err)
	}
}

func TestRunLeaseFinalCheckReadsPersistedExpiry(t *testing.T) {
	db := newRunLeaseTestDB(t)
	m := NewRunLeaseManager(db, nil)
	// Simulate a database-stored deadline different from the nominal TTL,
	// including precision conversion. The persisted deadline is authoritative.
	err := m.withLockedLeaseClock(context.Background(), "queued", func(ctx context.Context, tx *sql.Tx, now time.Time) error {
		return m.acquireAt(ctx, tx, "queued", "owner", now.Add(-time.Minute), time.Second)
	})
	if !errors.Is(err, ErrRunLeaseUnavailable) {
		t.Fatalf("expired stored deadline accepted: %v", err)
	}
	var token sql.NullString
	if err = db.QueryRow("SELECT execution_lease_token FROM agent_runs WHERE id='queued'").Scan(&token); err != nil || token.Valid {
		t.Fatal("expired claim committed", token, err)
	}
}
