package handlers

import (
	"context"
	"database/sql"
	"net/url"
	"os"
	"testing"
	"time"
)

func TestCheckpointDatabaseClockSQLite(t *testing.T) {
	db := newRunLeaseTestDB(t)
	checkCheckpointDatabaseClock(t, db, false)
}

func TestCheckpointDatabaseClockPostgres(t *testing.T) {
	raw := os.Getenv("WORKER_CLOCK_TEST_POSTGRES_URL")
	if raw == "" {
		t.Skip("requires disposable PostgreSQL")
	}
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() != "127.0.0.1" || u.Path != "/worker_clock_test" || u.RawQuery != "sslmode=disable" {
		t.Fatal("refusing non-fixture database")
	}
	db, err := sql.Open("postgres", raw)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	checkCheckpointDatabaseClock(t, db, true)
}

func checkCheckpointDatabaseClock(t *testing.T, db *sql.DB, postgres bool) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	first, err := NewRunLeaseManager(db, nil).checkpointDatabaseNow(ctx, tx)
	if err != nil {
		t.Fatal(err)
	}
	if postgres {
		// A transaction timestamp is frozen. Lease decisions must not use it.
		if _, err = tx.ExecContext(ctx, "SELECT pg_sleep(0.15)"); err != nil {
			t.Fatal(err)
		}
	} else {
		time.Sleep(150 * time.Millisecond)
	}
	second, err := NewRunLeaseManager(db, nil).checkpointDatabaseNow(ctx, tx)
	if err != nil {
		t.Fatal(err)
	}
	if second.Sub(first) < 100*time.Millisecond {
		t.Fatalf("database clock did not advance: %s -> %s", first, second)
	}
}
