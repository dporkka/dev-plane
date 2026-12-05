package agentvault

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	_ "github.com/mattn/go-sqlite3"
)

func outboxDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite3", filepath.Join(t.TempDir(), "outbox.db"))
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	migration, err := os.ReadFile("../../../../packages/db/migrations/030_agentvault_outbox.sql")
	if err != nil {
		t.Fatal(err)
	}
	up := strings.SplitN(string(migration), "-- +goose Down", 2)[0]
	if _, err = db.Exec(up); err != nil {
		t.Fatal(err)
	}
	return db
}

func fixtureReceipt(now time.Time) TaskCreatedReceipt {
	return TaskCreatedReceipt{TaskID: taskID, ProjectID: projectA, RepositoryID: repoID, Source: "web", CreatedAt: now}
}

func TestOutboxRollbackAndDurableReplay(t *testing.T) {
	db := outboxDB(t)
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	calls := 0
	var keys []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		var payload map[string]any
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Error(err)
			w.WriteHeader(400)
			return
		}
		keys = append(keys, payload["external_id"].(string))
		if calls == 1 {
			w.WriteHeader(503)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"path": keyedCapturePath(payload["external_id"].(string))})
	}))
	defer server.Close()
	client := NewScopedClient(server.URL, "fixture-token", projectA, "factory")
	box := NewOutbox(db, client)
	tx, err := db.BeginTx(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if err = box.Enqueue(t.Context(), tx, fixtureReceipt(now)); err != nil {
		t.Fatal(err)
	}
	if err = tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	if worked, err := box.DeliverOne(t.Context(), now); worked || err != nil {
		t.Fatalf("rolled back receipt delivered: %v %v", worked, err)
	}
	tx, err = db.BeginTx(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if err = box.Enqueue(t.Context(), tx, fixtureReceipt(now)); err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if worked, err := box.DeliverOne(t.Context(), now); !worked || err != nil {
		t.Fatalf("first attempt: %v %v", worked, err)
	}
	// Reconstruct the service, proving the pending state is not process memory.
	box = NewOutbox(db, client)
	if worked, err := box.DeliverOne(t.Context(), now); worked || err != nil {
		t.Fatalf("retry not bounded: %v %v", worked, err)
	}
	if worked, err := box.DeliverOne(t.Context(), now.Add(time.Minute)); !worked || err != nil {
		t.Fatalf("replay: %v %v", worked, err)
	}
	if calls != 2 || keys[0] != keys[1] {
		t.Fatalf("unstable retry identity: %v", keys)
	}
	if worked, err := box.DeliverOne(t.Context(), now.Add(time.Hour)); worked || err != nil {
		t.Fatalf("delivered row replayed: %v %v", worked, err)
	}
	var state string
	if err = db.QueryRow("SELECT state FROM agentvault_outbox").Scan(&state); err != nil || state != "delivered" {
		t.Fatalf("state %q: %v", state, err)
	}
}

func TestOutboxExpiredLeaseAndDestinationFence(t *testing.T) {
	db := outboxDB(t)
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls++; w.WriteHeader(200) }))
	defer server.Close()
	client := NewScopedClient(server.URL, "fixture-token", projectA, "factory")
	box := NewOutbox(db, client)
	tx, err := db.BeginTx(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if err = box.Enqueue(t.Context(), tx, fixtureReceipt(now)); err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	first, err := box.claim(t.Context(), now)
	if err != nil || first == nil {
		t.Fatalf("claim: %v %v", first, err)
	}
	if next, err := box.claim(t.Context(), now); err != nil || next != nil {
		t.Fatalf("double claim: %v %v", next, err)
	}
	foreign := NewOutbox(db, NewScopedClient(server.URL, "fixture-token", projectA, "different-vault"))
	if worked, err := foreign.DeliverOne(t.Context(), now.Add(time.Minute)); worked || err != nil {
		t.Fatalf("wrong destination: %v %v", worked, err)
	}
	second, err := box.claim(t.Context(), now.Add(time.Minute))
	if err != nil || second == nil {
		t.Fatalf("expired lease: %v %v", second, err)
	}
	if err = box.finish(t.Context(), first, now, nil); err == nil {
		t.Fatal("stale lease completed")
	}
	if err = box.finish(t.Context(), second, now, nil); err != nil {
		t.Fatal(err)
	}
	if calls != 0 {
		t.Fatal("claim unexpectedly contacted endpoint")
	}
}

func TestOutboxRetryLimit(t *testing.T) {
	db := outboxDB(t)
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls++; w.WriteHeader(503) }))
	defer server.Close()
	box := NewOutbox(db, NewScopedClient(server.URL, "fixture-token", projectA, "factory"))
	tx, err := db.BeginTx(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if err = box.Enqueue(t.Context(), tx, fixtureReceipt(now)); err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < maxOutboxAttempts; i++ {
		if worked, err := box.DeliverOne(t.Context(), now.Add(time.Duration(i)*time.Hour)); !worked || err != nil {
			t.Fatalf("attempt %d: %v %v", i, worked, err)
		}
	}
	if worked, err := box.DeliverOne(t.Context(), now.Add(24*time.Hour)); worked || err != nil {
		t.Fatalf("unbounded retry: %v %v", worked, err)
	}
	var state string
	if err = db.QueryRow("SELECT state FROM agentvault_outbox").Scan(&state); err != nil || state != "dead" || calls != maxOutboxAttempts {
		t.Fatalf("state %q calls %d: %v", state, calls, err)
	}
}

// The helper exits without finalizing the DB lease after an acknowledged
// delivery. The parent uses the same file-backed DB and reclaims the receipt.
func TestOutboxCrashChild(t *testing.T) {
	if os.Getenv("AGENTVAULT_TEST_CRASH_CHILD") != "1" {
		return
	}
	db, err := sql.Open("sqlite3", os.Getenv("AGENTVAULT_TEST_DB"))
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	client := NewScopedClient(os.Getenv("AGENTVAULT_TEST_ENDPOINT"), "fixture-token", projectA, "factory")
	box := NewOutbox(db, client)
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	c, err := box.claim(t.Context(), now)
	if err != nil || c == nil {
		t.Fatalf("child claim: %v", err)
	}
	if err = client.LogTaskCreated(t.Context(), c.receipt); err != nil {
		t.Fatal(err)
	}
	os.Exit(97)
}

func TestOutboxCrashAfterRemoteAcceptance(t *testing.T) {
	db := outboxDB(t)
	var dbPath string
	if err := db.QueryRow("SELECT file FROM pragma_database_list WHERE name='main'").Scan(&dbPath); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	var mu sync.Mutex
	var requests int
	accepted := map[string]int{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload map[string]any
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Error(err)
			w.WriteHeader(400)
			return
		}
		key, ok := payload["external_id"].(string)
		if !ok {
			t.Error("missing identity")
			w.WriteHeader(400)
			return
		}
		mu.Lock()
		requests++
		accepted[key]++
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"path": keyedCapturePath(payload["external_id"].(string))})
	}))
	defer server.Close()
	client := NewScopedClient(server.URL, "fixture-token", projectA, "factory")
	box := NewOutbox(db, client)
	tx, err := db.BeginTx(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if err = box.Enqueue(t.Context(), tx, fixtureReceipt(now)); err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestOutboxCrashChild$")
	cmd.Env = append(os.Environ(), "AGENTVAULT_TEST_CRASH_CHILD=1", "AGENTVAULT_TEST_DB="+dbPath, "AGENTVAULT_TEST_ENDPOINT="+server.URL)
	output, err := cmd.CombinedOutput()
	exit, ok := err.(*exec.ExitError)
	if !ok || exit.ExitCode() != 97 {
		t.Fatalf("unexpected child exit: %v %s", err, output)
	}
	var state string
	if err = db.QueryRow("SELECT state FROM agentvault_outbox").Scan(&state); err != nil || state != "pending" {
		t.Fatalf("lost recovery row: %q %v", state, err)
	}
	if worked, err := box.DeliverOne(t.Context(), now); worked || err != nil {
		t.Fatalf("live lease reclaimed: %v %v", worked, err)
	}
	box = NewOutbox(db, client)
	if worked, err := box.DeliverOne(t.Context(), now.Add(time.Minute)); !worked || err != nil {
		t.Fatalf("crash recovery: %v %v", worked, err)
	}
	mu.Lock()
	defer mu.Unlock()
	if requests != 2 || len(accepted) != 1 {
		t.Fatalf("replay changed identity: requests=%d keys=%v", requests, accepted)
	}
	if err = db.QueryRow("SELECT state FROM agentvault_outbox").Scan(&state); err != nil || state != "delivered" {
		t.Fatalf("unsettled recovery row: %q %v", state, err)
	}
}
