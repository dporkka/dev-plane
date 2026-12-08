package agentvault

import (
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	_ "github.com/lib/pq"
)

// Opt-in: a dedicated disposable PostgreSQL cluster and an exact-head
// AgentVault receiver started with an empty fixture vault.
func TestRealReceiverPostgresReplay(t *testing.T) {
	dsn := os.Getenv("AGENTVAULT_TEST_POSTGRES_DSN")
	endpoint := os.Getenv("AGENTVAULT_TEST_REAL_RECEIVER")
	vault := os.Getenv("AGENTVAULT_TEST_FIXTURE_VAULT")
	token := os.Getenv("AGENTVAULT_TEST_FIXTURE_TOKEN")
	if dsn == "" || endpoint == "" || vault == "" || token == "" {
		t.Skip("requires disposable receiver and PostgreSQL fixtures")
	}
	if !strings.Contains(dsn, "dbname=agentvault_fixture") || !strings.Contains(dsn, "host=/") {
		t.Fatal("require local Unix socket fixture database")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	var name string
	if err = db.QueryRow("SELECT current_database()").Scan(&name); err != nil || name != "agentvault_fixture" {
		t.Fatalf("not fixture DB: %v", err)
	}
	migration, err := os.ReadFile("../../../../packages/db/migrations/027_agentvault_outbox.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(strings.SplitN(string(migration), "-- +goose Down", 2)[0]); err != nil {
		t.Fatal(err)
	}
	client := NewScopedClient(endpoint, token, projectA, "factory")
	if os.Getenv("AGENTVAULT_TEST_RECEIPT_MODE") == "sha256-v1" {
		client = NewIntegrityScopedClient(endpoint, token, projectA, "factory")
	}
	if client == nil {
		t.Fatal("invalid fixture endpoint")
	}
	box := NewOutbox(db, client)
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	r := fixtureReceipt(now)
	tx, err := db.BeginTx(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if err = box.Enqueue(t.Context(), tx, r); err != nil {
		t.Fatal(err)
	}
	if err = tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	if got, err := box.claim(t.Context(), now); got != nil || err != nil {
		t.Fatalf("rollback visible: %v %v", got, err)
	}
	tx, err = db.BeginTx(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if err = box.Enqueue(t.Context(), tx, r); err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	c, err := box.claim(t.Context(), now)
	if err != nil || c == nil {
		t.Fatalf("claim: %v", err)
	}
	if err = client.LogTaskCreated(t.Context(), c.receipt); err != nil {
		t.Fatal(err)
	}
	// Simulate loss of local settlement after actual receiver acceptance.
	key := "dev-plane:task:" + taskID + ":created"
	path := filepath.Join(vault, keyedCapturePath(key))
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(before), key) {
		t.Fatal("missing stable receipt identity")
	}
	if got, err := box.claim(t.Context(), now); got != nil || err != nil {
		t.Fatalf("double claim: %v %v", got, err)
	}
	replacement := NewOutbox(db, client)
	if worked, err := replacement.DeliverOne(t.Context(), now.Add(time.Minute)); !worked || err != nil {
		t.Fatalf("replay: %v %v", worked, err)
	}
	if err = box.finish(t.Context(), c, now, nil); err == nil {
		t.Fatal("stale claim finalized")
	}
	var state string
	if err = db.QueryRow("SELECT state FROM agentvault_outbox WHERE task_id=$1", taskID).Scan(&state); err != nil || state != "delivered" {
		t.Fatalf("state %q: %v", state, err)
	}
	after, err := os.ReadFile(path)
	if err != nil || string(before) != string(after) {
		t.Fatalf("receiver changed original note: %v", err)
	}
	files, err := filepath.Glob(filepath.Join(vault, "00-inbox", "*.md"))
	if err != nil || len(files) != 1 {
		t.Fatalf("capture count %d: %v", len(files), err)
	}
	if err = client.LogTaskCreated(t.Context(), TaskCreatedReceipt{TaskID: taskID, ProjectID: projectB, RepositoryID: repoID, Source: "web", CreatedAt: now}); err == nil {
		t.Fatal("foreign receipt accepted")
	}
	if err = db.QueryRow("SELECT state FROM agentvault_outbox WHERE task_id='missing'").Scan(&state); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
}
