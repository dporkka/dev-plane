package agentvault

import (
	"database/sql"
	"errors"
	"testing"
	"time"
)

func TestDeadLetterRecoveryRequiresLiveAuthorityAndAudit(t *testing.T) {
	db := outboxDB(t)
	const org = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	const actor = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
	for _, q := range []string{
		"CREATE TABLE users(id TEXT PRIMARY KEY,organization_id TEXT,role TEXT,deleted_at TIMESTAMP)",
		"CREATE TABLE projects(id TEXT PRIMARY KEY,organization_id TEXT,deleted_at TIMESTAMP)",
		"CREATE TABLE repositories(id TEXT PRIMARY KEY,project_id TEXT,deleted_at TIMESTAMP)",
		"CREATE TABLE tasks(id TEXT PRIMARY KEY,project_id TEXT,repository_id TEXT,deleted_at TIMESTAMP)",
		"CREATE TABLE audit_logs(id TEXT PRIMARY KEY,organization_id TEXT,actor_type TEXT,actor_id TEXT,action TEXT,resource_type TEXT,resource_id TEXT,details TEXT,created_at TIMESTAMP)",
		"INSERT INTO users VALUES ('" + actor + "','" + org + "','member',NULL)",
		"INSERT INTO projects VALUES ('" + projectA + "','" + org + "',NULL)",
		"INSERT INTO repositories VALUES ('" + repoID + "','" + projectA + "',NULL)",
		"INSERT INTO tasks VALUES ('" + taskID + "','" + projectA + "','" + repoID + "',NULL)",
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	box := NewOutbox(db, NewScopedClient("http://127.0.0.1:1", "fixture-token", projectA, "factory"))
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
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
	if _, err = db.Exec("UPDATE agentvault_outbox SET state='dead',attempts=5"); err != nil {
		t.Fatal(err)
	}
	retryDeadLetter := func(b *Outbox, orgID string) error {
		return b.RecoverDeadLetter(t.Context(), taskID, actor, orgID, now)
	}
	if err = retryDeadLetter(box, org); !errors.Is(err, ErrRecoveryNotAdmitted) {
		t.Fatalf("member admitted: %v", err)
	}
	if _, err = db.Exec("UPDATE users SET role='owner'"); err != nil {
		t.Fatal(err)
	}
	if err = retryDeadLetter(box, projectB); !errors.Is(err, ErrRecoveryNotAdmitted) {
		t.Fatalf("foreign org admitted: %v", err)
	}
	foreign := NewOutbox(db, NewScopedClient("http://127.0.0.1:2", "fixture-token", projectA, "factory"))
	if err = retryDeadLetter(foreign, org); !errors.Is(err, ErrRecoveryNotAdmitted) {
		t.Fatalf("foreign destination admitted: %v", err)
	}
	if _, err = db.Exec("ALTER TABLE audit_logs RENAME TO audit_hidden"); err != nil {
		t.Fatal(err)
	}
	if err = retryDeadLetter(box, org); err == nil {
		t.Fatal("unaudited recovery succeeded")
	}
	var state string
	if err = db.QueryRow("SELECT state FROM agentvault_outbox").Scan(&state); err != nil || state != "dead" {
		t.Fatalf("unaudited state %s: %v", state, err)
	}
	if _, err = db.Exec("ALTER TABLE audit_hidden RENAME TO audit_logs"); err != nil {
		t.Fatal(err)
	}
	if err = retryDeadLetter(box, org); err != nil {
		t.Fatal(err)
	}
	var attempts int
	if err = db.QueryRow("SELECT state, attempts FROM agentvault_outbox").Scan(&state, &attempts); err != nil || state != "pending" || attempts != 0 {
		t.Fatalf("bad recovery %s %d %v", state, attempts, err)
	}
	if err = retryDeadLetter(box, org); !errors.Is(err, ErrRecoveryNotAdmitted) {
		t.Fatalf("nondead row recovered: %v", err)
	}
	var n int
	if err = db.QueryRow("SELECT count(*) FROM audit_logs WHERE actor_id=$1 AND action='agentvault.outbox.recover' AND resource_id=$2", actor, taskID).Scan(&n); err != nil || n != 1 {
		t.Fatalf("audit count %d %v", n, err)
	}
	if err = db.QueryRow("SELECT id FROM audit_logs WHERE actor_id='absent'").Scan(&state); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
}
